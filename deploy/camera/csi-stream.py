#!/usr/bin/python3
"""Serve one libcamera capture pipeline to the Centauri3D camera proxy."""

import json
import os
import re
import subprocess
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

BOUNDARY = b"--centauri3d"
RESOLUTION = {"width": 640, "height": 480}
LIBCAMERA_SOURCE = ["libcamerasrc", "!", "video/x-raw,width=640,height=480,framerate=10/1"]
OUTPUT = [
    "videoconvert", "!", "jpegenc", "quality=75", "!",
    "multipartmux", "boundary=centauri3d", "!", "fdsink", "fd=1",
]
BAYER = {
    "SBGGR10_1X10": "bggr10le",
    "SGBRG10_1X10": "gbrg10le",
    "SGRBG10_1X10": "grbg10le",
    "SRGGB10_1X10": "rggb10le",
}


def ov5647_source():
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
        device = subprocess.check_output(command + ["-e", "unicam-image"], text=True, timeout=5).strip()
        return [
            "v4l2src", f"device={device}", "io-mode=mmap", "!",
            f"video/x-bayer,format={BAYER[code[1]]},width=640,height=480", "!",
            "videorate", "max-rate=10", "!", "bayer2rgb", "!",
            "videoconvert", "!", "gamma", "gamma=1.8",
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
            frame = read_frame(pipe)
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


def main():
    source = ov5647_source() if os.environ.get("CSI_OV5647_RAW") == "1" else LIBCAMERA_SOURCE
    command = ["/usr/bin/gst-launch-1.0", "-q", *source, "!", *OUTPUT]
    with ThreadingHTTPServer(("127.0.0.1", 8088), CameraHandler) as server:
        server.frames = Frames()
        server.stream_slots = threading.BoundedSemaphore(8)
        server.timeout = 1
        with subprocess.Popen(command, stdout=subprocess.PIPE) as capture:
            reader = threading.Thread(target=server.frames.read_capture, args=(capture.stdout,), daemon=True)
            reader.start()
            try:
                while reader.is_alive() and time.monotonic() - server.frames.updated < 20:
                    server.handle_request()
                raise RuntimeError("CSI camera capture stopped")
            finally:
                if capture.poll() is None:
                    capture.kill()


if __name__ == "__main__":
    main()
