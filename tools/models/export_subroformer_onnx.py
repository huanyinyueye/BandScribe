"""Export the pinned SubRoformer mask network without shipping checkpoint weights."""

from __future__ import annotations

import argparse
import io
from pathlib import Path

import numpy as np
import onnx
import torch
import yaml
from onnx import TensorProto, external_data_helper, helper, numpy_helper

from tools.models.model_conversion_plan import describe, write_plan
from tools.models.msst_source import import_msst_model


class MaskNetwork(torch.nn.Module):
    def __init__(self, model):
        super().__init__()
        self.model = model

    def forward(self, features):
        return self.model.predict_mask(features)


def export(checkpoint: Path, config: Path, output: Path):
    params = yaml.load(config.read_text(encoding="utf-8"), Loader=yaml.FullLoader)
    model_class = import_msst_model("models.sub_roformer", "SBRoformer")
    network = model_class(**params["model"]).eval()
    network.load_state_dict(torch.load(checkpoint, map_location="cpu", weights_only=True))
    chunk = params["audio"]["chunk_size"]
    features = torch.zeros(
        1, network.feature_dim, chunk // network.sb_factor // network.stft_hop_length + 1,
        network.model_n_bands,
    )
    buffer = io.BytesIO()
    with torch.no_grad():
        torch.onnx.export(
            MaskNetwork(network), features, buffer, dynamo=False, opset_version=18,
            input_names=["features"], output_names=["masks"], do_constant_folding=False,
        )
    model = onnx.load_from_string(buffer.getvalue())
    tensors = describe(checkpoint)
    ranges = []
    casts = []
    offset = 0
    weights_name = "subroformer_masks.weights"
    with checkpoint.open("rb") as source:
        for initializer in model.graph.initializer:
            name = initializer.name
            tensor = tensors.get(name.removeprefix("model."))
            if tensor is None or list(tensor.shape) != list(initializer.dims):
                raise ValueError(f"initializer has no checkpoint tensor: {name}")
            source.seek(tensor.offset)
            if tensor.dtype == "F16":
                dtype = np.dtype("<f2")
                external_type = TensorProto.FLOAT16
            elif tensor.dtype == "F32":
                dtype = np.dtype("<f4")
                external_type = TensorProto.FLOAT
            else:
                raise ValueError(f"unexpected weight type {tensor.dtype}")
            raw = source.read(tensor.length)
            expected = np.frombuffer(raw, dtype).astype(np.float32).reshape(tensor.shape)
            if not np.array_equal(numpy_helper.to_array(initializer), expected):
                raise ValueError(f"checkpoint tensor differs from graph initializer: {name}")
            if external_type == TensorProto.FLOAT16:
                initializer.name += ".f16"
                casts.append(helper.make_node("Cast", [initializer.name], [name], to=TensorProto.FLOAT))
            initializer.data_type = external_type
            initializer.raw_data = raw
            external_data_helper.set_external_data(initializer, weights_name, offset, len(raw))
            initializer.ClearField("raw_data")
            ranges.append((tensor.offset, len(raw)))
            offset += len(raw)
    for node in reversed(casts):
        model.graph.node.insert(0, node)
    output.mkdir(parents=True, exist_ok=True)
    onnx.save_model(model, output / "subroformer_masks.onnx")
    write_plan(checkpoint, output / "subroformer_masks.copy.json", (weights_name, b"", ranges, None))
    filter_ranges = []
    for name, shape in (
        ("sb_filter.w", (128, 48000)),
        ("sb_filter.up", (12000,)),
        ("sb_filter.f_center", (128,)),
    ):
        tensor = tensors[name]
        if tensor.dtype != "F16" or tuple(tensor.shape) != shape:
            raise ValueError(f"unexpected SubRoformer filter type or shape: {name}")
        filter_ranges.append((tensor.offset, tensor.length))
    write_plan(
        checkpoint, output / "subroformer_filters.copy.json",
        ("subroformer_filters.f16", b"", filter_ranges, None),
    )


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("checkpoint", type=Path)
    parser.add_argument("config", type=Path)
    parser.add_argument("output", type=Path)
    args = parser.parse_args()
    torch.set_num_threads(4)
    export(args.checkpoint, args.config, args.output)
