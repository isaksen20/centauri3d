"""Keep a small local record of completed OctoPrint jobs."""
# SPDX-License-Identifier: MIT

import json
import logging
import os
import tempfile
import threading
import time
from pathlib import Path

import octoprint.plugin
from flask import jsonify
from octoprint.events import Events


class JobHistory(octoprint.plugin.EventHandlerPlugin, octoprint.plugin.SimpleApiPlugin):
    _lock = threading.Lock()
    _events = {
        Events.PRINT_DONE: "completed",
        Events.PRINT_FAILED: "failed",
        Events.PRINT_CANCELLED: "cancelled",
    }

    def is_api_protected(self):
        return True

    def is_api_adminonly(self):
        return True

    def _path(self):
        return Path(self.get_plugin_data_folder()) / "history.json"

    def _read(self):
        try:
            with self._path().open(encoding="utf-8") as source:
                jobs = json.load(source)
            return jobs if isinstance(jobs, list) else []
        except (OSError, ValueError):
            return []

    def on_api_get(self, request):
        with self._lock:
            return jsonify(jobs=self._read()[:100])

    def on_event(self, event, payload):
        outcome = self._events.get(event)
        if not outcome:
            return
        name = str(payload.get("name") or payload.get("path") or "").split("/")[-1][:200]
        if not name:
            return
        seconds = payload.get("time", 0)
        if not isinstance(seconds, (int, float)) or not 0 <= seconds <= 31_536_000:
            seconds = 0
        entry = {"file": name, "outcome": outcome, "time": int(time.time()), "duration": int(seconds)}
        with self._lock:
            previous = self._read()
            # OctoPrint may report both cancellation and failure for one job.
            if outcome == "failed" and previous and isinstance(previous[0], dict):
                last = previous[0]
                if (
                    last.get("file") == name
                    and last.get("outcome") == "cancelled"
                    and isinstance(last.get("time"), int)
                    and 0 <= entry["time"] - last["time"] <= 2
                ):
                    return
            output = self._path()
            temporary = None
            try:
                with tempfile.NamedTemporaryFile(
                    mode="w", encoding="utf-8", dir=output.parent, delete=False
                ) as dest:
                    temporary = dest.name
                    json.dump([entry] + previous[:99], dest, ensure_ascii=False)
                os.replace(temporary, output)
            except OSError:
                logging.getLogger(__name__).exception("Could not save print history")
            finally:
                if temporary and os.path.exists(temporary):
                    os.unlink(temporary)


__plugin_name__ = "Centauri3D Job History"
__plugin_description__ = "Records completed, failed and cancelled jobs locally."
__plugin_version__ = "1.0.0"
__plugin_pythoncompat__ = ">=3.9,<4"
__plugin_implementation__ = JobHistory()
