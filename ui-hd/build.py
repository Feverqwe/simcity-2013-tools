import argparse
from collections import defaultdict
from hashlib import sha256
from io import BytesIO
import json
from pathlib import Path
from struct import pack, pack_into, unpack
from time import monotonic

from PIL import Image, ImageChops, ImageFilter

from refpack import refpack
from texture_cache import ARCHIVE_SHA256, MODEL_SCALE, InferenceRequired, TextureCache, temporary_output
from world import SETS

PACKAGE_NAME = "000_Codex_UI_IllustrationJaNai.package"


class ResourceProgress:
    def __init__(self):
        self.last_update = 0

    def __call__(self, done, total):
        now = monotonic()
        if total and (done <= 1 or done == total or now - self.last_update >= 0.25):
            print(f"{done}/{total} resources", flush=True)
            self.last_update = now


def package_index(stream, package):
    header = stream.read(96)
    if header[:8] != b"DBPF\x03\0\0\0":
        raise ValueError(f"Unexpected DBPF version: {package}")
    count, = unpack("<I", header[36:40])
    offset, = unpack("<I", header[64:68])
    stream.seek(offset)
    flags, = unpack("<I", stream.read(4))
    if not 4 <= flags <= 7:
        raise ValueError(f"Unexpected index flags: {package}")
    shared = [unpack("<I", stream.read(4))[0] if flags & (1 << j) else None for j in range(3)]
    for _ in range(count):
        kind, group, high = [unpack("<I", stream.read(4))[0] if x is None else x for x in shared]
        instance, = unpack("<I", stream.read(4))
        slot = stream.tell()
        pos, stored, size, compression, _ = unpack("<IIIhH", stream.read(16))
        yield (kind, group, high, instance), slot, pos, stored & 0x7fffffff, size, compression


def extract(package, records=None, kinds=()):
    selected = None if records is None else {(r["kind"], r["group"], r["instance"]): r for r in records}
    with package.open("rb") as stream:
        matches = []
        for (kind, group, _, instance), _, pos, stored, size, compression in package_index(stream, package):
            if selected is None:
                row = dict(kind=kind, group=group, instance=instance) if kind in kinds else None
            else:
                row = selected.get((kind, group, instance))
            if row is not None:
                matches.append((row, pos, stored, size, compression))
        if selected is not None and len(matches) != len(selected):
            raise ValueError(f"Missing or duplicate resources in {package}")
        for row, pos, stored, size, compression in matches:
            stream.seek(pos)
            raw = stream.read(stored)
            if compression == -1:
                raw = refpack(raw, size)
            elif compression != 0:
                raise ValueError(f"Unsupported compression: {compression}")
            if len(raw) != size:
                raise ValueError("Unexpected decoded length")
            yield row, raw


def constrain_alpha(alpha, generated):
    size = generated.size
    nearest = Image.Resampling.NEAREST
    lower = alpha.filter(ImageFilter.MinFilter(3)).resize(size, nearest)
    upper = alpha.filter(ImageFilter.MaxFilter(3)).resize(size, nearest)
    coverage = ImageChops.darker(ImageChops.lighter(generated, lower), upper)
    bounds = alpha.resize(size, nearest).getbbox()
    result = Image.new("L", size)
    result.paste(coverage.crop(bounds), bounds)
    return result


def alpha_weighted_rgb(rgb, alpha, output_alpha):
    import numpy as np
    from scipy.ndimage import maximum_filter, minimum_filter

    size = output_alpha.size
    resample = Image.Resampling.LANCZOS
    coverage = np.asarray(alpha, dtype=np.float32)
    # Halving with Lanczos uses up to 12 native pixels along each axis.
    varying = minimum_filter(coverage, size=13)[::2, ::2] != maximum_filter(coverage, size=13)[::2, ::2]
    denominator = np.asarray(Image.fromarray(coverage).resize(size, resample))
    weighted = varying & (denominator > 0) & (np.asarray(output_alpha) != 0)
    output = np.array(rgb.resize(size, resample))
    source = np.asarray(rgb, dtype=np.float32)
    for channel in range(3):
        numerator = np.asarray(Image.fromarray(source[..., channel] * coverage).resize(size, resample))
        values = numerator[weighted] / denominator[weighted]
        output[..., channel][weighted] = np.clip(np.rint(values), 0, 255).astype(np.uint8)
    image = Image.fromarray(output)
    image.putalpha(output_alpha)
    return image


def render_weighted_png(textures, raw, source, source_alpha, size):
    recipe = b"alpha-weighted-x2/v1\0" + bytes.fromhex(ARCHIVE_SHA256)
    digest = sha256(recipe + raw).hexdigest()
    cache = textures.root / "InterfaceTextures" / f"{digest}.webp"
    if cache.is_file():
        with Image.open(cache) as image:
            if image.size != size or image.format != "WEBP":
                raise ValueError(f"Invalid cached texture. Delete this file and retry: {cache}")
            return image.convert("RGBA")

    native_size = source.width * MODEL_SCALE, source.height * MODEL_SCALE
    rgb = textures.render_rgb(source, native_size)
    model_alpha = textures.render_rgb(source_alpha, native_size)
    coverage = constrain_alpha(source_alpha, model_alpha.convert("L"))
    final_alpha = constrain_alpha(source_alpha, model_alpha.resize(size, Image.Resampling.LANCZOS).convert("L"))
    image = alpha_weighted_rgb(rgb, coverage, final_alpha)
    textures.save_image(cache, image, "WEBP", lossless=True, method=1, exact=True)
    return image


def render_interface_base(textures, raw, source, source_alpha, size):
    alpha = source_alpha.resize(size, Image.Resampling.LANCZOS)
    digest = sha256(raw).hexdigest()
    cache = textures.root / "InterfaceTextures" / f"{digest}.webp"
    legacy = textures.root / digest[:24] / "illustration.webp"
    cached = cache if cache.is_file() else legacy
    if cached.is_file():
        with Image.open(cached) as image:
            result = image.convert("RGBA")
        if result.size != size or ImageChops.difference(result.getchannel("A"), alpha).getbbox():
            raise ValueError(f"Invalid cached texture. Delete this file and retry: {cached}")
        return result

    result = textures.render(source, size, alpha)
    textures.save_image(cache, result, "WEBP", lossless=True, method=1)
    return result


def pad_transparent_edges(image):
    alpha = image.getchannel("A")
    minimum, maximum = alpha.getextrema()
    if minimum or not maximum:
        return image

    import numpy as np
    from scipy.ndimage import distance_transform_edt

    original = np.asarray(image)
    transparent = original[..., 3] == 0
    distances, nearest = distance_transform_edt(transparent, return_indices=True)
    edge = transparent & (distances <= 4)
    pixels = original.copy()
    rgb = pixels[..., :3]
    rgb[edge] = original[..., :3][tuple(nearest[:, edge])]
    if (not np.array_equal(original[..., 3], pixels[..., 3])
            or not np.array_equal(original[~transparent], pixels[~transparent])):
        raise ValueError("Edge padding changed alpha or visible RGB")
    return Image.fromarray(pixels)


def build(args):
    data_dir = args.game / "SimCityData"
    if not data_dir.is_dir():
        raise ValueError(f"Point --game at the installation folder containing SimCityData: {args.game}")
    rows = json.loads(Path(__file__).with_name("ui-manifest.json").read_text(encoding="utf-8"))
    if args.match:
        rows = [row for row in rows if args.match.casefold() in row["name"].casefold()]
        if not rows:
            raise ValueError(f"No matching textures: {args.match}")
    # The two logo resources share an ID. An overlay can only supply one version.
    groups = defaultdict(list)
    ids = set()
    for row in rows:
        key = row["kind"], row["group"], row["instance"]
        if row["name"] == "EP1_FEHub_LogoHexPattern.png" and row["package"] == "SimCity_App.package":
            continue
        if key in ids:
            raise ValueError(f"Duplicate resource ID: {row}")
        ids.add(key)
        groups[row["package"]].append(row)

    textures = TextureCache(args.cache, args.weights, args.device, cached_only=args.cached_only,
                            image_work_dirs=args.image_work_dir)
    count = len(ids)
    index_size = 8 + 28 * count
    header = bytearray(96)
    header[:4] = b"DBPF"
    for offset, value in [(4, 3), (36, count), (44, index_size), (60, 3), (64, 96)]:
        pack_into("<I", header, offset, value)

    destination = args.output.resolve()
    if destination.is_relative_to(args.game.resolve()):
        raise ValueError("Build the package outside the game directory, then install it after closing the game.")
    index = []
    progress = ResourceProgress()
    progress(0, count)
    with temporary_output(destination, args.ui_work_dir) as temporary:
        with temporary.open("wb") as output:
            output.write(header)
            output.seek(len(header) + index_size)
            for package, records in groups.items():
                for row, raw in extract(data_dir / package, records):
                    key = row["kind"], row["group"], row["instance"]
                    with Image.open(BytesIO(raw)) as original:
                        source = original.convert("RGBA")
                    size = source.width * 2, source.height * 2
                    source_alpha = source.getchannel("A")
                    low, high = source_alpha.getextrema()
                    if key[0] == 0x2F7D0004 and low != high:
                        result = render_weighted_png(textures, raw, source, source_alpha, size)
                    else:
                        result = render_interface_base(textures, raw, source, source_alpha, size)

                    encoded = BytesIO()
                    if key[0] == 0x2F7D0004:
                        result = pad_transparent_edges(result)
                        result.save(encoded, "PNG", compress_level=3)
                    elif key[0] == 0x3F8662EA and low == high == 255:
                        result.convert("RGB").save(encoded, "JPEG", quality=96, subsampling=0)
                    else:
                        raise ValueError(f"Unsupported image resource: {row['name']}")
                    data = encoded.getbuffer()
                    index.append((*key, output.tell(), len(data) | 0x80000000, len(data), 0))
                    output.write(data)
                    progress(len(index), count)
            if len(index) != count:
                raise ValueError(f"Expected {count} resources, received {len(index)}")
            output.seek(len(header))
            output.write(pack("<II", 4, 0))
            for entry in sorted(index):
                output.write(pack("<7I", *entry))
    print(f"Built {count} overrides: {destination}")


def main():
    parser = argparse.ArgumentParser(description="Prepare separate SimCity (2013) UI and world texture upgrades.")
    parser.add_argument("mode", nargs="?", choices=("ui", "world"), default="ui")
    parser.add_argument("--game", type=Path, required=True, help="installation folder containing SimCityData")
    parser.add_argument("--weights", type=Path, default=Path("IllustrationJaNai_V3detail.zip"))
    parser.add_argument("--device", choices=("auto", "cuda", "cpu"), default="auto")
    parser.add_argument("--cache", type=Path, default=Path(".illustration-cache"))
    parser.add_argument("--cached-only", action="store_true", help=argparse.SUPPRESS)
    parser.add_argument("--output", type=Path, help="UI package file or world output directory")
    parser.add_argument("--ui-work-dir", type=Path, help=argparse.SUPPRESS)
    parser.add_argument("--world-work-dir", type=Path, help=argparse.SUPPRESS)
    parser.add_argument("--image-work-dir", type=Path, action="append", default=[], help=argparse.SUPPRESS)
    parser.add_argument("--match", help="build a test package for filenames containing this text")
    parser.add_argument("--sets", nargs="+", choices=SETS, help="World sets to build (default: all)")
    args = parser.parse_args()
    if args.mode == "world":
        if args.ui_work_dir is not None:
            parser.error("--ui-work-dir is only supported in ui mode")
        if args.match:
            parser.error("--match is only supported in ui mode")
        from world import build_world

        try:
            build_world(args, extract, package_index, ResourceProgress())
        except InferenceRequired:
            parser.exit(3)
        except (OSError, ValueError, RuntimeError) as error:
            parser.exit(1, f"World build failed: {error}\n")
        return
    if args.sets:
        parser.error("--sets is only supported in world mode")
    if args.world_work_dir is not None:
        parser.error("--world-work-dir is only supported in world mode")
    args.output = args.output or Path(PACKAGE_NAME)
    if args.match and args.output.name == PACKAGE_NAME:
        parser.error("--match requires a separate --output filename")
    try:
        build(args)
    except InferenceRequired:
        parser.exit(3)
    except (OSError, ValueError, RuntimeError) as error:
        parser.exit(1, f"Build failed: {error}\n")


if __name__ == "__main__":
    main()
