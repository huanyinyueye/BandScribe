// C ABI over the DSP routines.
#include <algorithm>
#include <cmath>
#include <cstring>
#include <exception>
#include <limits>
#include <stdexcept>
#include <string>

#include "bsdsp.h"
#include "dsp.h"

namespace {

thread_local std::string g_error;

template <typename F>
auto guarded(F &&f) -> decltype(f()) {
    try {
        g_error.clear();
        return f();
    } catch (const std::exception &e) {
        g_error = e.what();
    } catch (...) {
        g_error = "unknown error";
    }
    return -1;
}

void check_signal(const float *y, int64_t n) {
    if (!y || n <= 0) throw std::invalid_argument("empty signal");
}

void check_stft(int32_t n_fft, int32_t hop) {
    if (n_fft < 2 || n_fft % 2 != 0) throw std::invalid_argument("n_fft must be even and at least 2");
    if (hop < 1) throw std::invalid_argument("hop must be positive");
}

}  // namespace

extern "C" {

int32_t bsdsp_subroformer_open(const uint16_t *filters, int64_t length, void **handle) {
    return guarded([&]() -> int32_t {
        if (!handle) throw std::invalid_argument("missing SubRoformer handle");
        *handle = bsdsp::open_subroformer(filters, length);
        return 0;
    });
}

void bsdsp_subroformer_close(void *handle) {
    bsdsp::close_subroformer(static_cast<bsdsp::SubRoformer *>(handle));
}

int32_t bsdsp_subroformer_features(const void *handle, const float *stereo, float *features) {
    return guarded([&]() -> int32_t {
        if (!handle || !stereo || !features) throw std::invalid_argument("missing SubRoformer input");
        bsdsp::subroformer_features(*static_cast<const bsdsp::SubRoformer *>(handle), stereo, features);
        return 0;
    });
}

int32_t bsdsp_subroformer_synthesize(const void *handle, const float *features, const float *mask,
                                   float *stereo) {
    return guarded([&]() -> int32_t {
        if (!handle || !features || !mask || !stereo) throw std::invalid_argument("missing SubRoformer input");
        bsdsp::subroformer_synthesize(*static_cast<const bsdsp::SubRoformer *>(handle), features, mask, stereo);
        return 0;
    });
}

int32_t bsdsp_scnet_features(const float *stereo, float *features) {
    return guarded([&]() -> int32_t {
        if (!stereo || !features) throw std::invalid_argument("missing SCNet input");
        bsdsp::scnet_features(stereo, features);
        return 0;
    });
}

int32_t bsdsp_scnet_synthesize(const float *spectrum, float *stereo) {
    return guarded([&]() -> int32_t {
        if (!spectrum || !stereo) throw std::invalid_argument("missing SCNet input");
        bsdsp::scnet_synthesize(spectrum, stereo);
        return 0;
    });
}

const char *bsdsp_error(void) { return g_error.c_str(); }

int32_t bsdsp_error_copy(char *out, int32_t capacity) {
    if (!out || capacity <= 0) return 0;
    const auto size = std::min(g_error.size(), static_cast<size_t>(capacity));
    std::memcpy(out, g_error.data(), size);
    return static_cast<int32_t>(size);
}

int64_t bsdsp_resample_capacity(int64_t frames, double in_rate, double out_rate) {
    return static_cast<int64_t>(static_cast<size_t>(frames) * out_rate / in_rate + 1);
}

int64_t bsdsp_resample(const float *in, int64_t frames, int32_t channels, double in_rate, double out_rate,
                       int32_t quality, float *out, int64_t out_capacity) {
    return guarded([&]() -> int64_t {
        if (!in || frames < 0) throw std::invalid_argument("bad input");
        std::vector<float> y = bsdsp::resample(in, frames, channels, in_rate, out_rate,
                                               static_cast<unsigned long>(quality));
        const int64_t written = static_cast<int64_t>(y.size()) / channels;
        if (written > out_capacity) throw std::length_error("output buffer too small");
        std::copy(y.begin(), y.end(), out);
        return written;
    });
}

int32_t bsdsp_pitch_shift(const float *y, int64_t n, double sr, double n_steps, float *out) {
    return guarded([&]() -> int32_t {
        check_signal(y, n);
        if (!(sr > 0)) throw std::invalid_argument("sr must be positive");
        std::vector<float> s = bsdsp::pitch_shift(y, n, sr, n_steps);
        std::copy(s.begin(), s.end(), out);
        return 0;
    });
}

int64_t bsdsp_stft_frames(int64_t n, int32_t hop) { return hop > 0 && n >= 0 ? 1 + n / hop : -1; }

int32_t bsdsp_melspectrogram(const float *y, int64_t n, double sr, int32_t n_fft, int32_t hop, int32_t n_mels,
                             float *out) {
    return guarded([&]() -> int32_t {
        check_signal(y, n);
        check_stft(n_fft, hop);
        if (n_mels < 1) throw std::invalid_argument("n_mels must be positive");
        int64_t frames = 0;
        const std::vector<float> S = bsdsp::power_spectrogram(y, n, n_fft, hop, &frames);
        const std::vector<float> fb = bsdsp::mel_filter(sr, n_fft, n_mels);
        const int bins = n_fft / 2 + 1;
        std::vector<double> row(frames);
        for (int m = 0; m < n_mels; ++m) {
            std::fill(row.begin(), row.end(), 0.0);
            for (int b = 0; b < bins; ++b) {
                const double w = fb[m * bins + b];
                if (w == 0) continue;
                const float *s = &S[b * frames];
                for (int64_t t = 0; t < frames; ++t) row[t] += w * s[t];
            }
            for (int64_t t = 0; t < frames; ++t) out[m * frames + t] = static_cast<float>(row[t]);
        }
        return 0;
    });
}

int32_t bsdsp_beat_log_mel(const float *y, int64_t n, float *out) {
    return guarded([&]() -> int32_t {
        check_signal(y, n);
        constexpr int fft = 1024, hop = 441, mels = 128, bins = fft / 2 + 1;
        bsdsp::Stft stft(y, n, fft, hop, false, true);
        const auto filter = bsdsp::mel_filter(22050, fft, mels, 30, 11000, false);
        std::vector<int> starts(mels, bins), ends(mels);
        for (int mel = 0; mel < mels; ++mel) {
            for (int bin = 0; bin < bins; ++bin) {
                if (filter[mel * bins + bin] > 0) {
                    starts[mel] = std::min(starts[mel], bin);
                    ends[mel] = bin + 1;
                }
            }
        }
        std::vector<bsdsp::cf> spectrum(bins);
        std::vector<float> magnitudes(bins);
        for (int64_t frame = 0; frame < stft.frames(); ++frame) {
            stft.column(frame, spectrum.data());
            for (int bin = 0; bin < bins; ++bin)
                magnitudes[bin] = std::abs(spectrum[bin]) / 32.0f;
            for (int mel = 0; mel < mels; ++mel) {
                float sum = 0;
                for (int bin = starts[mel]; bin < ends[mel]; ++bin)
                    sum += magnitudes[bin] * filter[mel * bins + bin];
                out[frame * mels + mel] = std::log1p(1000.0f * sum);
            }
        }
        return 0;
    });
}

int32_t bsdsp_chroma_stft(const float *y, int64_t n, double sr, int32_t n_fft, int32_t hop, float *out) {
    return guarded([&]() -> int32_t {
        check_signal(y, n);
        check_stft(n_fft, hop);
        const int n_chroma = 12;
        int64_t frames = 0;
        const std::vector<float> S = bsdsp::power_spectrogram(y, n, n_fft, hop, &frames);
        const int bins = n_fft / 2 + 1;
        const double tuning = bsdsp::estimate_tuning(S, bins, frames, sr);
        const std::vector<float> fb = bsdsp::chroma_filter(sr, n_fft, tuning, n_chroma);
        std::vector<float> raw(static_cast<size_t>(n_chroma) * frames);
        std::vector<double> row(frames);
        for (int c = 0; c < n_chroma; ++c) {
            std::fill(row.begin(), row.end(), 0.0);
            for (int b = 0; b < bins; ++b) {
                const double w = fb[c * bins + b];
                const float *s = &S[b * frames];
                for (int64_t t = 0; t < frames; ++t) row[t] += w * s[t];
            }
            for (int64_t t = 0; t < frames; ++t) raw[c * frames + t] = static_cast<float>(row[t]);
        }
        // util.normalize(norm=inf, axis=chroma): divide by the frame's max, leave silent frames alone.
        const double tiny = std::numeric_limits<float>::min();
        for (int64_t t = 0; t < frames; ++t) {
            double mx = 0;
            for (int c = 0; c < n_chroma; ++c) mx = std::max(mx, static_cast<double>(std::fabs(raw[c * frames + t])));
            if (mx < tiny) mx = 1.0;
            for (int c = 0; c < n_chroma; ++c)
                out[c * frames + t] = static_cast<float>(raw[c * frames + t] / mx);
        }
        return 0;
    });
}

int32_t bsdsp_chroma_cqt(const float *y, int64_t n, double sr, int32_t hop, float *out) {
    return guarded([&]() -> int32_t {
        check_signal(y, n);
        if (!out || !std::isfinite(sr) || sr <= 0 || hop <= 0)
            throw std::invalid_argument("bad chroma CQT parameters");
        bsdsp::chroma_cqt(y, n, sr, hop, out);
        return 0;
    });
}

}  // extern "C"
