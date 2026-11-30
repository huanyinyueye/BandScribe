#include "dsp.h"
#include "pocketfft_hdronly.h"

#include <algorithm>
#include <array>
#include <cmath>
#include <stdexcept>

namespace bsdsp {
namespace {

using Complex = pocketfft::detail::cmplx<float>;
using FFT = pocketfft::detail::pocketfft_c<float>;

constexpr int channels = 2;
constexpr int bands = 128;
constexpr int chunk = 96000;
constexpr int factor = 60;
constexpr int band_length = chunk / factor;
constexpr int analysis_taps = 48000 / factor;
constexpr int synthesis_taps = 12000 / factor;
constexpr int analysis_size = band_length + analysis_taps;
constexpr int synthesis_size = band_length + synthesis_taps;
constexpr int stft_size = 32;
constexpr int stft_hop = 8;
constexpr int stft_frames = 1 + band_length / stft_hop;
constexpr float sample_rate = 48000.0f;
constexpr float pi = 3.14159265358979323846f;
const float stft_scale = 1.0f / std::sqrt(static_cast<float>(stft_size));

float decode_half(uint16_t bits) {
    const int exponent = (bits >> 10) & 31;
    const int mantissa = bits & 1023;
    if (exponent == 31) throw std::invalid_argument("non-finite SubRoformer filter");
    const float value = exponent == 0 ? std::ldexp(static_cast<float>(mantissa), -24)
                                      : std::ldexp(static_cast<float>(1024 + mantissa), exponent - 25);
    return bits & 32768 ? -value : value;
}

size_t feature_index(int channel, int band, int time, int bin) {
    const int feature = (channel * stft_size + bin) * 2;
    return (feature * stft_frames + time) * bands + band;
}

int reflect(int index) {
    if (index < 0) return -index;
    return index < band_length ? index : 2 * (band_length - 1) - index;
}

}  // namespace

class SubRoformer {
public:
    explicit SubRoformer(const uint16_t *filters)
        : analysis_filters_(bands * factor * analysis_size, Complex(0, 0)),
          synthesis_filters_(factor * synthesis_size, Complex(0, 0)),
          carriers_(bands * chunk), baseband_(bands * band_length) {
        const auto *up = filters + bands * factor * analysis_taps;
        const auto *center = up + factor * synthesis_taps;
        for (int band = 0; band < bands; ++band) {
            const float omega = decode_half(center[band]) / (sample_rate / 2) * pi;
            for (int frame = 0; frame < chunk; ++frame) {
                const float angle = omega * static_cast<float>(frame);
                carriers_[band * chunk + frame] = {std::cos(angle), std::sin(angle)};
            }
            for (int index = 0; index < band_length; ++index) {
                const auto carrier = carriers_[band * chunk + index * factor];
                baseband_[band * band_length + index] = {carrier.r, -carrier.i};
            }
            for (int phase = 0; phase < factor; ++phase) {
                auto *spectrum = analysis_filters_.data() + (band * factor + phase) * analysis_size;
                for (int tap = 0; tap < analysis_taps; ++tap) {
                    const int index = (analysis_taps - 1 - tap) * factor + phase;
                    spectrum[tap].r = decode_half(filters[band * factor * analysis_taps + index]);
                }
                analysis_fft_.exec(spectrum, 1.0f, true);
            }
        }
        for (int phase = 0; phase < factor; ++phase) {
            auto *spectrum = synthesis_filters_.data() + phase * synthesis_size;
            for (int tap = 0; tap < synthesis_taps; ++tap) {
                spectrum[tap].r = decode_half(up[tap * factor + phase]);
            }
            synthesis_fft_.exec(spectrum, 1.0f, true);
        }
        for (int index = 0; index < stft_size; ++index) {
            window_[index] = 0.5f - 0.5f * std::cos(2 * pi * index / stft_size);
        }
        for (int time = 0; time < stft_frames; ++time) {
            for (int index = 0; index < stft_size; ++index) {
                normalization_[time * stft_hop + index] += window_[index] * window_[index];
            }
        }
    }

    void features(const float *stereo, float *output) const {
        std::vector<Complex> analytic(chunk);
        std::vector<Complex> phases(factor * analysis_size, Complex(0, 0));
        std::vector<Complex> filtered(analysis_size);
        for (int channel = 0; channel < channels; ++channel) {
            for (int frame = 0; frame < chunk; ++frame) {
                analytic[frame] = {stereo[frame * channels + channel], 0};
            }
            analytic_fft_.exec(analytic.data(), 1.0f, true);
            for (int bin = 1; bin < chunk / 2; ++bin) {
                analytic[bin] *= 2.0f;
            }
            std::fill(analytic.begin() + chunk / 2 + 1, analytic.end(), Complex(0, 0));
            analytic_fft_.exec(analytic.data(), 1.0f / chunk, false);
            for (int phase = 0; phase < factor; ++phase) {
                auto *spectrum = phases.data() + phase * analysis_size;
                for (int index = 0; index < band_length; ++index) {
                    spectrum[index] = analytic[index * factor + phase];
                }
                std::fill(spectrum + band_length, spectrum + analysis_size, Complex(0, 0));
                analysis_fft_.exec(spectrum, 1.0f, true);
            }
            for (int band = 0; band < bands; ++band) {
                std::fill(filtered.begin(), filtered.end(), Complex(0, 0));
                for (int phase = 0; phase < factor; ++phase) {
                    const auto *input = phases.data() + phase * analysis_size;
                    const auto *filter = analysis_filters_.data() + (band * factor + phase) * analysis_size;
                    for (int bin = 0; bin < analysis_size; ++bin) {
                        filtered[bin] += input[bin] * filter[bin];
                    }
                }
                analysis_fft_.exec(filtered.data(), 1.0f / analysis_size, false);
                auto *signal = filtered.data() + analysis_taps / 2 - 1;
                for (int index = 0; index < band_length; ++index) {
                    signal[index] = signal[index] * baseband_[band * band_length + index];
                }
                for (int time = 0; time < stft_frames; ++time) {
                    std::array<Complex, stft_size> spectrum;
                    for (int index = 0; index < stft_size; ++index) {
                        const int sample = reflect(time * stft_hop - stft_size / 2 + index);
                        spectrum[index] = signal[sample] * window_[index];
                    }
                    stft_fft_.exec(spectrum.data(), stft_scale, true);
                    for (int bin = 0; bin < stft_size; ++bin) {
                        const size_t index = feature_index(channel, band, time, bin);
                        output[index] = spectrum[bin].r;
                        output[index + stft_frames * bands] = spectrum[bin].i;
                    }
                }
            }
        }
    }

    void synthesize(const float *features, const float *mask, float *stereo) const {
        std::fill(stereo, stereo + chunk * channels, 0.0f);
        std::vector<Complex> padded(band_length + stft_size);
        std::vector<Complex> spectrum(synthesis_size);
        std::vector<Complex> phase_signal(synthesis_size);
        for (int channel = 0; channel < channels; ++channel) {
            for (int band = 0; band < bands; ++band) {
                std::fill(padded.begin(), padded.end(), Complex(0, 0));
                for (int time = 0; time < stft_frames; ++time) {
                    std::array<Complex, stft_size> frame;
                    for (int bin = 0; bin < stft_size; ++bin) {
                        const size_t real = feature_index(channel, band, time, bin);
                        const size_t imag = real + stft_frames * bands;
                        frame[bin] = Complex(features[real], features[imag]) * Complex(mask[real], mask[imag]);
                    }
                    stft_fft_.exec(frame.data(), stft_scale, false);
                    for (int index = 0; index < stft_size; ++index) {
                        padded[time * stft_hop + index] += frame[index] * window_[index];
                    }
                }
                for (int index = 0; index < band_length; ++index) {
                    const int sample = index + stft_size / 2;
                    spectrum[index] = padded[sample] * (factor / normalization_[sample]);
                }
                std::fill(spectrum.begin() + band_length, spectrum.end(), Complex(0, 0));
                synthesis_fft_.exec(spectrum.data(), 1.0f, true);
                for (int phase = 0; phase < factor; ++phase) {
                    const auto *filter = synthesis_filters_.data() + phase * synthesis_size;
                    for (int bin = 0; bin < synthesis_size; ++bin) {
                        phase_signal[bin] = spectrum[bin] * filter[bin];
                    }
                    synthesis_fft_.exec(phase_signal.data(), 1.0f / synthesis_size, false);
                    for (int index = 0; index < band_length; ++index) {
                        const int frame = index * factor + phase;
                        const auto value = phase_signal[index + synthesis_taps / 2];
                        const auto carrier = carriers_[band * chunk + frame];
                        stereo[frame * channels + channel] += (value * carrier).r;
                    }
                }
            }
        }
    }

private:
    FFT analytic_fft_{chunk};
    FFT analysis_fft_{analysis_size};
    FFT synthesis_fft_{synthesis_size};
    FFT stft_fft_{stft_size};
    std::vector<Complex> analysis_filters_, synthesis_filters_, carriers_, baseband_;
    std::array<float, stft_size> window_{};
    std::array<float, band_length + stft_size> normalization_{};
};

SubRoformer *open_subroformer(const uint16_t *filters, int64_t length) {
    constexpr int filter_count = bands * factor * analysis_taps + factor * synthesis_taps + bands;
    if (!filters || length != filter_count) throw std::invalid_argument("invalid SubRoformer filters");
    return new SubRoformer(filters);
}

void close_subroformer(SubRoformer *model) {
    delete model;
}

void subroformer_features(const SubRoformer &model, const float *stereo, float *features) {
    model.features(stereo, features);
}

void subroformer_synthesize(const SubRoformer &model, const float *features, const float *mask, float *stereo) {
    model.synthesize(features, mask, stereo);
}

}  // namespace bsdsp
