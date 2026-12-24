"""Optional localhost image embedding adapter for the Homebox experiment.

Install torch, transformers and Pillow in a dedicated environment. Supply a
local CLIP model directory; no model download is initiated by this script.
The service accepts bounded JSON and never stores or logs images.
"""
import argparse
import base64
import io
import json
from http.server import BaseHTTPRequestHandler, HTTPServer

MAX_BYTES = 8 * 1024 * 1024


def main():
    import torch
    from PIL import Image
    from transformers import CLIPModel, CLIPProcessor

    parser = argparse.ArgumentParser()
    parser.add_argument("--model-path", required=True)
    parser.add_argument("--model-id", required=True)
    parser.add_argument("--port", type=int, default=8989)
    args = parser.parse_args()
    processor = CLIPProcessor.from_pretrained(args.model_path, local_files_only=True)
    model = CLIPModel.from_pretrained(args.model_path, local_files_only=True).eval()
    Image.MAX_IMAGE_PIXELS = 16 * 1024 * 1024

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
            if self.path != "/embed":
                self.reply(404, {"error": "not found"})
                return
            try:
                length = int(self.headers.get("Content-Length", "0"))
                if not 0 < length <= 4 * ((MAX_BYTES + 2) // 3) + 4096:
                    raise ValueError()
                request = json.loads(self.rfile.read(length))
                if request["model"] != args.model_id:
                    raise ValueError()
                has_image = "imageBase64" in request
                has_text = "text" in request
                if not has_image and not has_text:
                    raise ValueError()
                inputs = {}
                if has_image:
                    raw = base64.b64decode(request["imageBase64"], validate=True)
                    if not 0 < len(raw) <= MAX_BYTES:
                        raise ValueError()
                    with Image.open(io.BytesIO(raw)) as image:
                        if image.width * image.height > Image.MAX_IMAGE_PIXELS:
                            raise ValueError()
                        inputs["images"] = image.convert("RGB")
                if has_text:
                    text = request["text"]
                    if not isinstance(text, str) or not 0 < len(text) <= 8192:
                        raise ValueError()
                    inputs["text"] = [text]
                    inputs["truncation"] = True
                tensor = processor(**inputs, return_tensors="pt")
                with torch.inference_mode():
                    if has_image and has_text:
                        result = model(**tensor)
                        # This reference CLIP adapter interpolates the two
                        # paired projected embeddings, not cross-attention.
                        features = result.image_embeds + result.text_embeds
                    else:
                        features = model.get_image_features(**tensor) if has_image else model.get_text_features(**tensor)
                        if not isinstance(features, torch.Tensor):
                            features = features.pooler_output
                    vector = torch.nn.functional.normalize(features, dim=-1)[0].tolist()
                self.reply(200, {"model": args.model_id, "embedding": vector})
            except Exception:
                # No request, image, model exception or credentials in logs.
                self.reply(400, {"error": "invalid image or inference failure"})

    server = HTTPServer(("127.0.0.1", args.port), Handler)
    server.serve_forever()


if __name__ == "__main__":
    main()
