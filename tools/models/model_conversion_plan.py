"""Generate copy plans for pinned separator and Beat This! checkpoints."""

from __future__ import annotations

import argparse
import hashlib
import io
import json
import math
import struct
import zipfile
from dataclasses import dataclass
from pathlib import Path

from tools.models.ckpt_reader import _StorageType, _Unpickler

DTYPES = {"FloatStorage": ("F32", 4), "HalfStorage": ("F16", 2),
          "DoubleStorage": ("F64", 8), "LongStorage": ("I64", 8),
          "IntStorage": ("I32", 4), "ShortStorage": ("I16", 2),
          "CharStorage": ("I8", 1), "ByteStorage": ("U8", 1), "BoolStorage": ("BOOL", 1)}


@dataclass(frozen=True)
class Tensor:
    dtype: str
    shape: tuple[int, ...]
    offset: int
    length: int


def rebuild(storage, offset, shape, stride, *_):
    dtype, width = DTYPES[storage[0]]
    elements = 1
    for dimension, step in reversed(list(zip(shape, stride, strict=True))):
        if dimension > 1 and step != elements:
            raise ValueError("checkpoint tensor requires a strided copy")
        elements *= dimension
    if offset < 0 or offset + elements > storage[2]:
        raise ValueError("checkpoint tensor exceeds storage")
    return Tensor(dtype, shape, storage[1] + offset * width, elements * width)


class DescribeCheckpoint(_Unpickler):
    def find_class(self, module, name):
        if module == "torch._utils" and name in ("_rebuild_tensor", "_rebuild_tensor_v2"):
            return rebuild
        return super().find_class(module, name)

    def persistent_load(self, pid):
        kind, storage_type, key, _location, count = pid
        if kind != "storage" or not isinstance(storage_type, _StorageType):
            raise ValueError(f"unknown checkpoint storage {pid!r}")
        entry = self._archive.getinfo(f"{self._prefix}/data/{key}")
        if entry.compress_type != zipfile.ZIP_STORED:
            raise ValueError(f"{entry.filename} is compressed")
        source = self._archive.fp
        source.seek(entry.header_offset + 26)
        name_len, extra_len = struct.unpack("<HH", source.read(4))
        return storage_type.name, entry.header_offset + 30 + name_len + extra_len, count


def describe(path):
    with zipfile.ZipFile(path) as archive:
        entry = next(n for n in archive.namelist() if n.endswith("/data.pkl"))
        prefix = entry.removesuffix("/data.pkl")
        byteorder = f"{prefix}/byteorder"
        if byteorder in archive.namelist() and archive.read(byteorder) != b"little":
            raise ValueError("expected little-endian checkpoint")
        tensors = DescribeCheckpoint(io.BytesIO(archive.read(entry)), archive, prefix).load()
    for key in ("state_dict", "model", "model_state_dict", "state"):
        if isinstance(tensors.get(key), dict) and tensors[key]:
            tensors = tensors[key]
            break
    return {name: tensor for name, tensor in tensors.items() if isinstance(tensor, Tensor)}


def separator_plan(tensors):
    header = {}
    ranges = []
    offset = 0
    for name, tensor in sorted(tensors.items()):
        if name.endswith(".rotary_embed.freqs"):
            continue
        header[name] = {"dtype": tensor.dtype, "shape": tensor.shape,
                        "data_offsets": [offset, offset + tensor.length]}
        ranges.append([tensor.offset, tensor.length])
        offset += tensor.length
    header = json.dumps(header, separators=(",", ":")).encode()
    header += b" " * (-len(header) % 8)
    return "model.safetensors", struct.pack("<Q", len(header)) + header, ranges, None


def beat_plan(tensors, manifest):
    ranges = []
    output = 0
    for item in sorted(manifest["tensors"], key=lambda item: item["offset"]):
        tensor = tensors.get(manifest.get("key_prefix", "") + item["key"], tensors.get(item["key"]))
        if (tensor is None or list(tensor.shape) != item["shape"]
                or item["dtype"] != "float32" or tensor.dtype != "F32"
                or tensor.length != item["length"] or output != item["offset"]
                or tensor.length != math.prod(item["shape"]) * 4):
            raise ValueError(f"cannot copy Beat This! tensor {item['key']}")
        ranges.append([tensor.offset, tensor.length])
        output += tensor.length
    if output != manifest["size_bytes"]:
        raise ValueError("Beat This! output length does not match the graph")
    return manifest["weights"], b"", ranges, manifest["sha256"]


def write_plan(checkpoint, path, plan):
    import base64

    name, prefix, ranges, expected = plan
    target = hashlib.sha256(prefix)
    with checkpoint.open("rb") as source:
        digest = hashlib.file_digest(source, "sha256").hexdigest()
        for offset, length in ranges:
            source.seek(offset)
            data = source.read(length)
            if len(data) != length:
                raise ValueError(f"truncated checkpoint {checkpoint}")
            target.update(data)
    if expected and target.hexdigest() != expected:
        raise ValueError(f"{name} hash does not match the shipped graph")
    path.write_text(json.dumps({
        "source_sha256": digest, "target": name, "target_sha256": target.hexdigest(),
        "prefix": base64.b64encode(prefix).decode(), "ranges": ranges,
    }, separators=(",", ":")) + "\n", encoding="ascii", newline="\n")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("model", choices=["bs_roformer_sw", "htdemucs_6s", "mvsep_mega53", "beat_this"])
    parser.add_argument("checkpoint", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--beat-manifest", type=Path, default=Path(
        "bandscribe/models/onnx/beat_this_final0.manifest.json"))
    args = parser.parse_args()
    tensors = describe(args.checkpoint)
    if args.model == "beat_this":
        plan = beat_plan(tensors, json.loads(args.beat_manifest.read_text(encoding="utf-8")))
    else:
        plan = separator_plan(tensors)
    write_plan(args.checkpoint, args.output, plan)


if __name__ == "__main__":
    main()
