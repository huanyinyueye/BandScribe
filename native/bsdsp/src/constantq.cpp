#include <algorithm>
#include <array>
#include <cmath>
#include <limits>
#include <numeric>
#include <stdexcept>
#include <utility>

#include "dsp.h"
#include "pocketfft_hdronly.h"
#include "soxr.h"

namespace bsdsp {
namespace {

constexpr int chroma_bins = 12;
constexpr int octave_bins = 36;
constexpr int octaves = 7;
constexpr int bins = octave_bins * octaves;
using Basis = std::vector<std::pair<int, cf>>;

Basis wavelet(double length, double frequency, double sr, int fft_size,
              const pocketfft::detail::pocketfft_c<float> &plan) {
    const int first = static_cast<int>(std::floor(-length / 2));
    const int size = static_cast<int>(std::floor(length / 2)) - first;
    const std::vector<double> window = hann(size);
    const double norm = std::accumulate(window.begin(), window.end(), 0.0);
    const int left = (fft_size - size) / 2;
    std::vector<pocketfft::detail::cmplx<float>> data(fft_size, {0, 0});
    for (int sample = 0; sample < size; ++sample) {
        const double phase = (first + sample) * 2 * M_PI * frequency / sr;
        const double amp = window[sample] / norm;
        const float gain = static_cast<float>(length / fft_size);
        data[left + sample] = {static_cast<float>(amp * std::cos(phase)) * gain,
                               static_cast<float>(amp * std::sin(phase)) * gain};
    }
    plan.exec(data.data(), 1.0f, true);

    std::vector<float> magnitude(fft_size / 2 + 1);
    for (size_t index = 0; index < magnitude.size(); ++index)
        magnitude[index] = std::hypot(data[index].r, data[index].i);
    const float total = std::accumulate(magnitude.begin(), magnitude.end(), 0.0f);
    auto sorted = magnitude;
    std::sort(sorted.begin(), sorted.end());
    float cumulative = 0;
    float threshold = 0;
    for (const float amp : sorted) {
        cumulative += amp / total;
        if (cumulative >= 0.01) {
            threshold = amp;
            break;
        }
    }
    Basis basis;
    for (int index = 0; index < static_cast<int>(magnitude.size()); ++index)
        if (magnitude[index] >= threshold) basis.emplace_back(index, cf(data[index].r, data[index].i));
    return basis;
}

std::vector<float> downsample(const float *y, int64_t n, int factor) {
    auto output = resample(y, n, 1, factor, 1, SOXR_HQ);
    output.resize((n + factor - 1) / factor);
    const double scale = std::sqrt(1.0 / factor);
    for (float &sample : output) sample = static_cast<float>(sample / scale);
    return output;
}

}  // namespace

void chroma_cqt(const float *y, int64_t n, double sr, int hop, float *out) {
    const int64_t frames = 1 + n / hop;
    int64_t tuning_frames;
    auto mag = power_spectrogram(y, n, 2048, 512, &tuning_frames);
    for (float &value : mag) value = std::sqrt(value);
    const double tuning = estimate_tuning(mag, 1025, tuning_frames, sr, octave_bins);
    const double c1 = 440 * std::exp2((24.0 - 69.0) / 12);
    const double spacing = std::exp2(2.0 / octave_bins);
    const double quality = (spacing + 1) / (spacing - 1);
    std::array<double, bins> frequencies;
    for (int bin = 0; bin < bins; ++bin)
        frequencies[bin] = c1 * std::exp2((tuning + bin) / octave_bins);
    const double cutoff = frequencies.back() * (1 + 0.75 / quality);
    if (cutoff > sr / 2) throw std::invalid_argument("CQT frequencies exceed Nyquist");

    int early_factor = 1;
    int local_hop = hop;
    double local_rate = sr;
    for (int reserved = 1 << (octaves - 1); local_hop % (2 * reserved) == 0 &&
         local_rate / 2 > 4 * cutoff && n >= 2 * early_factor; early_factor *= 2) {
        local_hop /= 2;
        local_rate /= 2;
    }
    std::vector<float> audio;
    if (early_factor > 1) audio = downsample(y, n, early_factor);
    std::vector<float> magnitudes(bins * frames);

    for (int octave = octaves - 1; octave >= 0; --octave) {
        const int first = octave * octave_bins;
        int fft_size = 2;
        while (fft_size < quality * local_rate / frequencies[first]) fft_size *= 2;
        const pocketfft::detail::pocketfft_c<float> plan(fft_size);
        std::array<Basis, octave_bins> basis;
        std::array<double, octave_bins> scale;
        for (int index = 0; index < octave_bins; ++index) {
            const double frequency = frequencies[first + index];
            const double length = quality * local_rate / frequency;
            basis[index] = wavelet(length, frequency, local_rate, fft_size, plan);
            scale[index] = std::sqrt(length);
        }
        const float *samples = audio.empty() ? y : audio.data();
        const int64_t length = audio.empty() ? n : static_cast<int64_t>(audio.size());
        Stft stft(samples, length, fft_size, local_hop, true);
        std::vector<cf> column(stft.bins());
        for (int64_t frame = 0; frame < frames; ++frame) {
            stft.column(frame, column.data());
            for (int index = 0; index < octave_bins; ++index) {
                cf response(0, 0);
                for (const auto &[coefficient, weight] : basis[index])
                    response += column[coefficient] * weight;
                magnitudes[(first + index) * frames + frame] =
                    static_cast<float>(std::abs(response) / scale[index]);
            }
        }
        if (octave > 0 && local_hop % 2 == 0) {
            audio = downsample(samples, length, 2);
            local_hop /= 2;
            local_rate /= 2;
        }
    }

    for (int64_t frame = 0; frame < frames; ++frame) {
        std::array<float, chroma_bins> chroma{};
        for (int bin = 0; bin < bins; ++bin)
            chroma[((bin + 1) / 3) % chroma_bins] += magnitudes[bin * frames + frame];
        const float peak = *std::max_element(chroma.begin(), chroma.end());
        const float norm = peak < std::numeric_limits<float>::min() ? 1.0f : peak;
        for (int pitch = 0; pitch < chroma_bins; ++pitch)
            out[pitch * frames + frame] = chroma[pitch] / norm;
    }
}

}  // namespace bsdsp
