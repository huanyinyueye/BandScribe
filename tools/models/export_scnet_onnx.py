"""Export the pinned SCNet XL network between the native STFT and inverse STFT."""

from __future__ import annotations

import argparse
import io
import math
from pathlib import Path

import numpy as np
import onnx
import torch
import yaml
from onnx import TensorProto, external_data_helper, numpy_helper

from tools.models.model_conversion_plan import describe, write_plan
from tools.models.msst_source import import_msst_model


class SpectralSCNet(torch.nn.Module):
    def __init__(self, model, frames):
        super().__init__()
        self.model = model
        samples = torch.arange(frames, dtype=torch.float64)
        angles = 2 * math.pi / frames * samples[:, None] * samples[:frames // 2 + 1]
        scale = math.sqrt(frames)
        self.register_buffer("cosine", (angles.cos() / scale).float())
        self.register_buffer("sine", (angles.sin() / scale).float())
        factor = torch.full((frames // 2 + 1,), 2, dtype=torch.float64)
        factor[[0, -1]] = 1
        self.register_buffer("inverse_cosine", (angles.T.cos() * factor[:, None] / scale).float())
        self.register_buffer("inverse_sine", (angles.T.sin() * factor[:, None] / scale).float())

    def forward(self, spectrum):
        signal = spectrum
        skips = []
        for encoder in self.model.encoder:
            signal, skip, lengths, original = encoder(signal)
            skips.append((skip, lengths, original))
        for layer, rnn in enumerate(self.model.separation_net.dp_modules):
            signal = rnn(signal)
            if layer % 2 == 0:
                signal = torch.cat((signal @ self.cosine, signal @ -self.sine), dim=1)
            else:
                real, imag = signal.chunk(2, dim=1)
                signal = real @ self.inverse_cosine - imag @ self.inverse_sine
        for fusion, decoder in self.model.decoder:
            skip, lengths, original = skips.pop()
            signal = decoder(fusion(signal, skip), lengths, original)
        return signal


def export(checkpoint, config, output):
    params = yaml.full_load(config.read_text(encoding="utf-8"))
    model = import_msst_model("models.scnet", "SCNet")(**params["model"]).eval()
    model.load_state_dict(torch.load(checkpoint, map_location="cpu", weights_only=True))
    size = params["audio"]["chunk_size"]
    hop = model.hop_length
    frames = (size // hop + 1) | 1
    frames += 1
    bins = model.stft_config["n_fft"] // 2 + 1
    wrapper = SpectralSCNet(model, frames).eval()
    with torch.no_grad():
        buffer = io.BytesIO()
        torch.onnx.export(
            wrapper, torch.zeros(1, 4, bins, frames), buffer,
            input_names=["spectrum"], output_names=["stems"], dynamo=False, opset_version=18,
            do_constant_folding=False,
        )
    graph = onnx.load_from_string(buffer.getvalue())
    tensors = describe(checkpoint)
    ranges = []
    offset = 0
    weights_name = "scnet_xl.weights"
    with checkpoint.open("rb") as source:
        for initializer in graph.graph.initializer:
            tensor = tensors.get(initializer.name.removeprefix("model."))
            if tensor is None:
                if initializer.name not in {"cosine", "sine", "inverse_cosine", "inverse_sine"}:
                    raise ValueError(f"unexpected SCNet initializer: {initializer.name}")
                continue
            if tensor.dtype != "F32" or list(tensor.shape) != list(initializer.dims):
                raise ValueError(f"unexpected SCNet tensor: {initializer.name} ({tensor})")
            source.seek(tensor.offset)
            raw = source.read(tensor.length)
            expected = np.frombuffer(raw, "<f4").reshape(tensor.shape)
            if not np.array_equal(numpy_helper.to_array(initializer), expected):
                raise ValueError(f"SCNet graph weight differs from the checkpoint: {initializer.name}")
            initializer.data_type = TensorProto.FLOAT
            initializer.raw_data = raw
            external_data_helper.set_external_data(initializer, weights_name, offset, len(raw))
            initializer.ClearField("raw_data")
            ranges.append((tensor.offset, len(raw)))
            offset += len(raw)
    onnx.save_model(graph, output / "scnet_xl.onnx")
    write_plan(checkpoint, output / "scnet_xl.copy.json", (weights_name, b"", ranges, None))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("checkpoint", type=Path)
    parser.add_argument("config", type=Path)
    parser.add_argument("output", type=Path)
    args = parser.parse_args()
    torch.set_num_threads(4)
    args.output.mkdir(parents=True, exist_ok=True)
    export(args.checkpoint, args.config, args.output)
