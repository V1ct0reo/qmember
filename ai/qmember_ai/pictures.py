"""Reading the pictures a request carries."""

from __future__ import annotations

import io

from PIL import Image, ImageOps

# The server sends its own posters, at most 1600 pixels long. Anything far beyond is a mistake.
Image.MAX_IMAGE_PIXELS = 50_000_000


class BadPicture(ValueError):
    pass


def read(data: bytes) -> Image.Image:
    try:
        with Image.open(io.BytesIO(data), formats=("JPEG", "PNG", "WEBP")) as im:
            return ImageOps.exif_transpose(im).convert("RGB")
    except Exception as e:  # noqa: BLE001 - Pillow raises many kinds for broken files
        raise BadPicture("not a picture this service reads (JPEG, PNG or WebP)") from e
