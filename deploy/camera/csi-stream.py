#!/usr/bin/python3
"""Serve one libcamera capture pipeline to the Centauri3D camera proxy."""

import json
import os
import re
import socketserver
import subprocess
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

BOUNDARY = b"--centauri3d"
RESOLUTION = {"width": 640, "height": 480}
LIBCAMERA_SOURCE = ["libcamerasrc", "!", "video/x-raw,width=640,height=480,framerate=10/1"]
OUTPUT = [
    "!", "multipartmux", "boundary=centauri3d", "!", "fdsink", "fd=1",
]
LEVELS = {"brightness": (-30, 30, 0), "contrast": (50, 150, 100),
          "saturation": (0, 180, 100), "gamma": (50, 250, 150)}
DEFAULTS = {name: limits[2] for name, limits in LEVELS.items()} | {
    "auto_exposure": True, "white_balance": True,
}
BAYER = {
    "SBGGR10_1X10": "bggr10le",
    "SGBRG10_1X10": "gbrg10le",
    "SGRBG10_1X10": "grbg10le",
    "SRGGB10_1X10": "rggb10le",
}


class PictureSettings:
    def __init__(self, path, raw):
        self.path = path
        self.raw = raw
        self.lock = threading.Lock()
        self.reload = threading.Event()
        self.values = DEFAULTS.copy()
        try:
            self.values = self.validate(json.loads(path.read_text()))
        except FileNotFoundError:
            pass
        except ValueError:
            print("Invalid saved picture settings; using defaults", flush=True)

    def validate(self, values):
        if not isinstance(values, dict) or values.keys() != DEFAULTS.keys():
            raise ValueError("Invalid picture settings")
        for name, (low, high, _) in LEVELS.items():
            if type(values[name]) is not int or not low <= values[name] <= high:
                raise ValueError("Invalid picture level")
        for name in ("auto_exposure", "white_balance"):
            if type(values[name]) is not bool:
                raise ValueError("Invalid picture mode")
        return values

    def get(self):
        with self.lock:
            return self.values.copy()

    def save(self, values):
        self.validate(values)
        with self.lock:
            if values == self.values:
                return
            temp = self.path.with_suffix(".tmp")
            temp.write_text(json.dumps(values) + "\n")
            temp.replace(self.path)
            self.values = values
            self.reload.set()


class PictureControl(socketserver.StreamRequestHandler):
    def handle(self):
        self.request.settimeout(2)
        picture = self.server.picture
        try:
            request = json.loads(self.rfile.readline(1024))
            if not isinstance(request, dict):
                raise ValueError("Invalid camera request")
            if request.get("action") == "save":
                picture.save(request.get("values"))
            elif request.get("action") != "get":
                raise ValueError("Invalid camera action")
            result = {"values": picture.get(), "sensor_controls": picture.raw}
            self.wfile.write(json.dumps(result).encode() + b"\n")
        except (OSError, ValueError):
            try:
                self.wfile.write(b'{"error":"Camera settings could not be applied"}\n')
            except OSError:
                pass


def ov5647_source(picture):
    """Configure the raw capture path used by the upstream Pi 3 Unicam graph."""
    for media in sorted(Path("/dev").glob("media[0-9]*")):
        command = ["/usr/bin/media-ctl", "-d", str(media)]
        graph = subprocess.run(command + ["-p"], capture_output=True, text=True, timeout=5)
        sensor = re.search(r"^- entity \d+: (ov5647 [\da-f]+-[\da-f]+) \(", graph.stdout, re.M)
        if not sensor or not re.search(r"^- entity \d+: unicam \(", graph.stdout, re.M):
            continue
        pad = f'"{sensor[1]}":0'
        sensor_format = subprocess.check_output(command + ["--get-v4l2", pad], text=True, timeout=5)
        code = re.search(r"fmt:(\w+)/", sensor_format)
        if not code or code[1] not in BAYER:
            raise RuntimeError("Unsupported OV5647 Bayer format")
        image_format = f"[fmt:{code[1]}/640x480]"
        subprocess.run(command + ["-V", f"{pad} {image_format}"], check=True, timeout=5)
        subprocess.run(command + ["-V", f'"unicam":0 {image_format}'], check=True, timeout=5)
        sensor_device = subprocess.check_output(command + ["-e", sensor[1]], text=True, timeout=5).strip()
        auto = picture["auto_exposure"]
        controls = f"auto_exposure={int(not auto)},gain_automatic={int(auto)},white_balance_automatic={int(picture['white_balance'])}"
        if not auto:
            controls += ",exposure=500,analogue_gain=32"
        subprocess.run(["/usr/bin/v4l2-ctl", "-d", sensor_device, "--set-ctrl=" + controls], timeout=5)
        device = subprocess.check_output(command + ["-e", "unicam-image"], text=True, timeout=5).strip()
        return [
            "v4l2src", f"device={device}", "io-mode=mmap", "!",
            f"video/x-bayer,format={BAYER[code[1]]},width=640,height=480", "!",
            "videorate", "max-rate=10", "!", "bayer2rgb",
        ]
    raise RuntimeError("OV5647 not found on an upstream Unicam media device")


def read_frame(pipe):
    delimiter = pipe.readline(256)
    if delimiter == b"\r\n":
        delimiter = pipe.readline(256)
    if delimiter != BOUNDARY + b"\r\n":
        raise EOFError("CSI camera stopped producing MJPEG frames")
    if pipe.readline(256) != b"Content-Type: image/jpeg\r\n":
        raise ValueError("Unexpected CSI camera frame type")
    length = pipe.readline(256).removeprefix(b"Content-Length: ")
    size = int(length)
    if not 4 <= size <= 4 << 20 or pipe.readline(256) != b"\r\n":
        raise ValueError("Invalid CSI frame length")
    frame = pipe.read(size)
    if len(frame) != size or not frame.startswith(b"\xff\xd8") or not frame.endswith(b"\xff\xd9"):
        raise ValueError("Invalid CSI JPEG")
    return frame


class Frames:
    def __init__(self):
        self.condition = threading.Condition()
        self.image = None
        self.number = 0
        self.updated = time.monotonic()

    def read_capture(self, pipe):
        while True:
            try:
                frame = read_frame(pipe)
            except EOFError:
                return
            with self.condition:
                self.image = frame
                self.number += 1
                self.updated = time.monotonic()
                self.condition.notify_all()

    def get(self):
        with self.condition:
            if time.monotonic() - self.updated > 3:
                return None
            return self.image

    def next(self, previous):
        with self.condition:
            if self.condition.wait_for(lambda: self.number != previous, timeout=5):
                return self.number, self.get()
            return previous, None


class CameraHandler(BaseHTTPRequestHandler):
    def setup(self):
        self.request.settimeout(6)
        super().setup()

    def log_message(self, *_args):
        pass

    def send_content(self, kind, body):
        self.send_response(200)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        frames = self.server.frames
        try:
            if self.path == "/state":
                source = {
                    "online": frames.get() is not None,
                    "resolution": RESOLUTION,
                }
                self.send_content("application/json", json.dumps({"result": {"source": source}}).encode())
            elif self.path == "/snapshot":
                frame = frames.get()
                if frame is None:
                    self.send_error(503)
                else:
                    self.send_content("image/jpeg", frame)
            elif self.path == "/stream":
                if not self.server.stream_slots.acquire(blocking=False):
                    self.send_error(503)
                    return
                try:
                    self.stream(frames)
                finally:
                    self.server.stream_slots.release()
            else:
                self.send_error(404)
        except (BrokenPipeError, ConnectionResetError, TimeoutError):
            pass

    def stream(self, frames):
        if frames.get() is None:
            self.send_error(503)
            return
        self.send_response(200)
        self.send_header("Content-Type", "multipart/x-mixed-replace; boundary=centauri3d")
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        number = 0
        while True:
            number, frame = frames.next(number)
            if frame is None:
                return
            headers = b"\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n" % len(frame)
            self.wfile.write(BOUNDARY + headers + frame + b"\r\n")


def capture_loop(server, settings):
    while True:
        settings.reload.clear()
        picture = settings.get()
        source = ov5647_source(picture) if settings.raw else LIBCAMERA_SOURCE
        command = [
            "/usr/bin/gst-launch-1.0", "-q", *source, "!", "videoconvert", "!",
            "gamma", f"gamma={picture['gamma']/100}", "!", "videobalance",
            *(f"{name}={picture[name]/100}" for name in ("brightness", "contrast", "saturation")),
            "!", "videoconvert", "!", "jpegenc", "quality=80", *OUTPUT,
        ]
        with subprocess.Popen(command, stdout=subprocess.PIPE) as capture:
            reader = threading.Thread(target=server.frames.read_capture, args=(capture.stdout,), daemon=True)
            reader.start()
            started = time.monotonic()
            try:
                while not settings.reload.is_set():
                    if not reader.is_alive() or time.monotonic() - max(started, server.frames.updated) >= 20:
                        raise RuntimeError("CSI camera capture stopped")
                    server.handle_request()
            finally:
                if capture.poll() is None:
                    capture.kill()
                reader.join(timeout=2)


def main():
    raw = os.environ.get("CSI_OV5647_RAW") == "1"
    state = Path(os.environ["STATE_DIRECTORY"])
    socket = Path(os.environ["RUNTIME_DIRECTORY"]) / "control.sock"
    socket.unlink(missing_ok=True)
    picture = PictureSettings(state / "picture.json", raw)
    with socketserver.UnixStreamServer(str(socket), PictureControl) as control:
        control.picture = picture
        socket.chmod(0o660)
        threading.Thread(target=control.serve_forever, daemon=True).start()
        with ThreadingHTTPServer(("127.0.0.1", 8088), CameraHandler) as server:
            server.frames = Frames()
            server.stream_slots = threading.BoundedSemaphore(8)
            server.timeout = 0.25
            capture_loop(server, picture)


if __name__ == "__main__":
    main()
