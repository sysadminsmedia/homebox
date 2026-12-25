"""Optional local Grounding DINO detector and sentence-transformers reranker.

Models must already exist on disk. This reference service downloads nothing,
binds to loopback, validates bounded requests, and never logs user content.
Install torch, transformers, pillow and sentence-transformers separately.
"""

import argparse
import base64
import inspect
import io
import json
import math
from http.server import BaseHTTPRequestHandler, HTTPServer

MAX_IMAGE_BYTES = 8 * 1024 * 1024
MAX_REQUEST = 4 * ((MAX_IMAGE_BYTES + 2) // 3) + 4096
MAX_PIXELS = 16 * 1024 * 1024
MAX_DOCUMENTS = 40


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--detector-path")
    parser.add_argument("--detector-id", default="local-grounding-dino")
    parser.add_argument("--reranker-path")
    parser.add_argument("--reranker-id", default="local-cross-encoder")
    parser.add_argument("--port", type=int, default=8990)
    args = parser.parse_args()
    if not (args.detector_path or args.reranker_path):
        parser.error("provide at least one local model directory")

    import torch
    from PIL import Image

    Image.MAX_IMAGE_PIXELS = MAX_PIXELS
    device = "cuda" if torch.cuda.is_available() else "cpu"
    detector = processor = reranker = None
    if args.detector_path:
        from transformers import AutoModelForZeroShotObjectDetection, AutoProcessor

        processor = AutoProcessor.from_pretrained(
            args.detector_path, local_files_only=True, trust_remote_code=False
        )
        detector = AutoModelForZeroShotObjectDetection.from_pretrained(
            args.detector_path, local_files_only=True, trust_remote_code=False
        ).to(device).eval()
    if args.reranker_path:
        from sentence_transformers import CrossEncoder

        reranker = CrossEncoder(
            args.reranker_path, local_files_only=True,
            trust_remote_code=False, device=device,
        )

    def regions(payload):
        if detector is None or payload.get("model") != args.detector_id:
            raise ValueError()
        text = payload.get("text", "")
        if not isinstance(text, str) or len(text) > 512:
            raise ValueError()
        if not text.strip():
            return {"model": args.detector_id, "boxes": []}
        raw = base64.b64decode(payload["imageBase64"], validate=True)
        if not 0 < len(raw) <= MAX_IMAGE_BYTES:
            raise ValueError()
        with Image.open(io.BytesIO(raw)) as source:
            if source.width * source.height > MAX_PIXELS:
                raise ValueError()
            image = source.convert("RGB")
        width, height = image.size
        prompt = text.strip().lower().rstrip(".") + "."
        inputs = processor(images=image, text=prompt, return_tensors="pt").to(device)
        with torch.inference_mode():
            outputs = detector(**inputs)
        method = processor.post_process_grounded_object_detection
        # Transformers versions use either threshold or box_threshold.
        params = inspect.signature(method).parameters
        score_key = "threshold" if "threshold" in params else "box_threshold"
        detected = method(
            outputs, inputs.input_ids, target_sizes=[(height, width)],
            text_threshold=0.25, **{score_key: 0.25},
        )[0]
        boxes = []
        for box, confidence in zip(detected["boxes"].tolist(), detected["scores"].tolist()):
            x0, y0, x1, y1 = box
            x0, y0 = min(1, max(0, x0 / width)), min(1, max(0, y0 / height))
            x1, y1 = min(1, max(0, x1 / width)), min(1, max(0, y1 / height))
            if not all(math.isfinite(v) for v in (x0, y0, x1, y1, confidence)):
                continue
            if x1 - x0 >= 0.05 and y1 - y0 >= 0.05:
                boxes.append({
                    "x": x0, "y": y0, "width": x1 - x0,
                    "height": y1 - y0, "score": min(1, max(0, confidence)),
                })
        boxes.sort(key=lambda b: -b["score"])
        return {"model": args.detector_id, "boxes": boxes[:16]}

    def rerank(payload):
        if reranker is None or payload.get("model") != args.reranker_id:
            raise ValueError()
        query, documents = payload.get("query"), payload.get("documents")
        if not isinstance(query, str) or not 0 < len(query) <= 2048:
            raise ValueError()
        if not isinstance(documents, list) or not 0 < len(documents) <= MAX_DOCUMENTS:
            raise ValueError()
        if not all(isinstance(d, str) and len(d) <= 4096 for d in documents):
            raise ValueError()
        # Explicit binary sigmoid projection; the operator must calibrate
        # thresholds for the selected binary relevance checkpoint.
        scores = reranker.predict(
            [(query, doc) for doc in documents],
            activation_fn=torch.nn.Sigmoid(), show_progress_bar=False,
        )
        if getattr(scores, "ndim", 0) != 1 or len(scores) != len(documents):
            raise ValueError()
        result = []
        for index, value in enumerate(scores):
            score = float(value)
            if not math.isfinite(score) or not 0 <= score <= 1:
                raise ValueError()
            result.append({"index": index, "relevance_score": score})
        result.sort(key=lambda r: (-r["relevance_score"], r["index"]))
        return {"results": result}

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *_):
            pass

        def reply(self, status, payload):
            data = json.dumps(payload, allow_nan=False).encode()
            self.send_response(status)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)

        def do_POST(self):
            try:
                length = int(self.headers.get("Content-Length", "0"))
                if not 0 < length <= MAX_REQUEST:
                    raise ValueError()
                payload = json.loads(self.rfile.read(length))
                if self.path == "/regions":
                    result = regions(payload)
                elif self.path == "/rerank":
                    result = rerank(payload)
                else:
                    self.reply(404, {"error": "not found"})
                    return
                self.reply(200, result)
            except Exception:
                self.reply(400, {"error": "invalid request or inference failure"})

    HTTPServer(("127.0.0.1", args.port), Handler).serve_forever()


if __name__ == "__main__":
    main()
