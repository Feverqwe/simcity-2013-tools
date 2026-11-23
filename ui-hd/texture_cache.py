"""Reuse native model output independently of game texture packaging."""
from contextlib import contextmanager
from hashlib import file_digest, sha256
from pathlib import Path
from struct import pack
from tempfile import NamedTemporaryFile
from zipfile import ZipFile

from PIL import Image

ARCHIVE_SHA256 = "27749962bc934779f867730cdb10617e3d7475313f920a7a966c56b75dbdbeda"
MODEL_FILE = "4x_IllustrationJaNai_V3detail_HAT_L_28k_bf16.safetensors"
MODEL_SCALE = 4
TILE_SIZE = 96
TILE_PADDING = 16


def model_image(model, tensor, *, block, pad):
    import torch

    _, _, height, width = tensor.shape
    scale = model.scale
    output = torch.empty((3, height * scale, width * scale), dtype=torch.uint8, device="cpu")
    with torch.inference_mode():
        for y in range(0, height, block):
            for x in range(0, width, block):
                right, bottom = min(x + block, width), min(y + block, height)
                left0, top0 = max(0, x - pad), max(0, y - pad)
                patch = tensor[:, :, top0:min(bottom+pad, height), left0:min(right+pad, width)]
                result = model(patch.contiguous().to(model.device))[0]
                dx, dy = (x-left0)*scale, (y-top0)*scale
                result = result[:, dy:dy+(bottom-y)*scale, dx:dx+(right-x)*scale]
                output[:, y*scale:bottom*scale, x*scale:right*scale] = result.clamp(0, 1).mul(255).round().byte().cpu()
    raw = output.permute(1, 2, 0).contiguous().numpy().tobytes()
    return Image.frombytes("RGB", (width*scale, height*scale), raw)


def load_model(archive_path, device):
    from safetensors.torch import load
    from spandrel import ModelLoader
    import torch

    with archive_path.open("rb") as archive_file:
        if file_digest(archive_file, "sha256").hexdigest() != ARCHIVE_SHA256:
            raise ValueError(f"Unexpected model archive checksum: {archive_path}")
    with ZipFile(archive_path) as archive:
        weights = load(archive.read(MODEL_FILE))
    model = ModelLoader(device="cpu").load_from_state_dict(weights).eval()
    return model.to(device=device, dtype=torch.float32)


@contextmanager
def temporary_output(path, work_dir=None):
    path.parent.mkdir(parents=True, exist_ok=True)
    directory = work_dir or path.parent
    if work_dir is not None:
        if work_dir.parent.resolve() != path.parent.resolve():
            raise ValueError(f"Put the work directory beside the output: {path}")
        work_dir.mkdir(mode=0o700, exist_ok=True)
    with NamedTemporaryFile(dir=directory, suffix=".tmp", delete=False) as file:
        temporary = Path(file.name)
    try:
        yield temporary
        temporary.replace(path)
    finally:
        temporary.unlink(missing_ok=True)


class InferenceRequired(Exception):
    pass


class TextureCache:
    def __init__(self, root, weights, device, *, cached_only=False, image_work_dirs=()):
        self.root = root
        self.weights = weights
        self.device = device
        self.model = None
        self.cached_only = cached_only
        self.image_work_dirs = {path.parent.resolve(): path for path in image_work_dirs}

    def save_image(self, path, image, image_format, **options):
        work_dir = self.image_work_dirs[path.parent.resolve()] if self.image_work_dirs else None
        with temporary_output(path, work_dir) as temporary:
            image.save(temporary, image_format, **options)

    def render(self, source, size, alpha):
        result = self.render_rgb(source, size)
        result.putalpha(alpha)
        return result

    def render_rgb(self, source, size):
        rgb = source.convert("RGB")
        pixels = rgb.tobytes()
        key = sha256(ARCHIVE_SHA256.encode("ascii"))
        key.update(pack("<5I", MODEL_SCALE, TILE_SIZE, TILE_PADDING, *rgb.size))
        key.update(pixels)
        path = self.root / "UpscaledImages" / f"{key.hexdigest()}.png"
        expected = rgb.width * MODEL_SCALE, rgb.height * MODEL_SCALE
        if path.is_file():
            with Image.open(path) as cached:
                if cached.size != expected or cached.mode != "RGB":
                    raise ValueError(f"Invalid cached image. Remove it and retry: {path}")
                result = cached.copy()
        else:
            result = self.infer(pixels, rgb.size)
            if result.size != expected:
                raise ValueError("Unexpected model output size")
            self.save_image(path, result, "PNG", compress_level=1)
        if result.size != size:
            result = result.resize(size, Image.Resampling.LANCZOS)
        return result

    def infer(self, pixels, size):
        if self.cached_only:
            raise InferenceRequired
        import torch

        if self.model is None:
            device = self.device
            if device == "auto":
                device = "cuda" if torch.cuda.is_available() else "cpu"
            if device == "cuda" and not torch.cuda.is_available():
                raise ValueError("CUDA unavailable. Install a CUDA build of PyTorch or use --device cpu.")
            torch.set_num_threads(min(torch.get_num_threads(), 4))
            print(f"Loading IllustrationJaNai HAT-L on {device}", flush=True)
            self.model = load_model(self.weights, device)
        width, height = size
        tensor = torch.frombuffer(bytearray(pixels), dtype=torch.uint8)
        tensor = tensor.reshape(height, width, 3).permute(2, 0, 1).unsqueeze(0).float() / 255
        return model_image(self.model, tensor, block=TILE_SIZE, pad=TILE_PADDING)
