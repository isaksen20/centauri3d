#!/usr/bin/env python3
"""Score a local camera JPEG with the PrintSheriff LiteRT model."""
import sys

from ai_edge_litert.interpreter import Interpreter
import numpy as np
from PIL import Image

Image.MAX_IMAGE_PIXELS = 8_000_000
with Image.open(sys.stdin.buffer, formats=("JPEG",)) as frame:
    if frame.width * frame.height > Image.MAX_IMAGE_PIXELS:
        raise ValueError("Camera frame too large")
    side = min(frame.size)
    horizontal = {"left": 0, "center": (frame.width - side) // 2, "right": frame.width - side}
    left, top = horizontal[sys.argv[2]], (frame.height - side) // 2
    pixels = np.asarray(frame.convert("RGB").crop((left, top, left + side, top + side))
                        .resize((224, 224), Image.Resampling.BILINEAR), dtype=np.float32)

model = Interpreter(model_path=sys.argv[1], num_threads=1)
model.allocate_tensors()
model.set_tensor(model.get_input_details()[0]["index"], pixels[np.newaxis])
model.invoke()
print(float(model.get_tensor(model.get_output_details()[0]["index"]).item()))
