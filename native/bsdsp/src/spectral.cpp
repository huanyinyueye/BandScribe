// STFT, phase vocoder, ISTFT, resampling and pitch shifting (librosa.core.spectrum, librosa.effects,
// librosa.core.audio.resample, python-soxr's csoxr_divide_proc).
#include <algorithm>
#include <cmath>
#include <limits>
#include <stdexcept>

#include "dsp.h"
#include "pocketfft_hdronly.h"
#include "soxr.h"

namespace bsdsp {

using RPlanD = pocketfft::detail::pocketfft_r<double>;
using RPlanF = pocketfft::detail::pocketfft_r<float>;

namespace {

constexpr int scnet_chunk = 485100;
constexpr int scnet_fft = 4096;
constexpr int scnet_hop = 1024;
constexpr int scnet_frames = 476;
constexpr int scnet_length = (scnet_frames - 1) * scnet_hop;
constexpr int scnet_bins = scnet_fft / 2 + 1;
constexpr int scnet_plane = scnet_bins * scnet_frames;
constexpr float scnet_scale = 1.0f / 64;

}  // namespace

void scnet_features(const float *stereo, float *features) {
    std::vector<float> signal(scnet_length);
    std::vector<cf> column(scnet_bins);
    for (int channel = 0; channel < 2; ++channel) {
        for (int frame = 0; frame < scnet_chunk; ++frame) {
            signal[frame] = stereo[2 * frame + channel];
        }
        Stft stft(signal.data(), scnet_length, scnet_fft, scnet_hop, true, true);
        auto *real = features + 2 * channel * scnet_plane;
        auto *imag = real + scnet_plane;
        for (int time = 0; time < scnet_frames; ++time) {
            stft.column(time, column.data());
            for (int bin = 0; bin < scnet_bins; ++bin) {
                const int index = bin * scnet_frames + time;
                real[index] = column[bin].real() * scnet_scale;
                imag[index] = column[bin].imag() * scnet_scale;
            }
        }
    }
}

void scnet_synthesize(const float *spectrum, float *stereo) {
    RPlanF plan(scnet_fft);
    std::vector<float> column(scnet_fft);
    std::vector<float> signal(scnet_chunk);
    std::vector<int> counts(scnet_chunk);
    for (int channel = 0; channel < 2; ++channel) {
        const auto *real = spectrum + 2 * channel * scnet_plane;
        const auto *imag = real + scnet_plane;
        std::fill(signal.begin(), signal.end(), 0.0f);
        for (int time = 0; time < scnet_frames; ++time) {
            column[0] = real[time];
            column.back() = real[(scnet_bins - 1) * scnet_frames + time];
            for (int bin = 1; bin < scnet_bins - 1; ++bin) {
                const int index = bin * scnet_frames + time;
                column[2 * bin - 1] = real[index];
                column[2 * bin] = imag[index];
            }
            plan.exec(column.data(), scnet_scale, false);
            const int start = time * scnet_hop - scnet_fft / 2;
            const int first = std::max(0, -start);
            const int last = std::min(scnet_fft, scnet_chunk - start);
            for (int index = first; index < last; ++index) {
                signal[start + index] += column[index];
                if (channel == 0) ++counts[start + index];
            }
        }
        for (int frame = 0; frame < scnet_chunk; ++frame) {
            stereo[2 * frame + channel] = signal[frame] / counts[frame];
        }
    }
}

std::vector<double> hann(int n) {
    // scipy general_cosine(n + 1, [0.5, 0.5]) truncated to n; fac = np.linspace(-pi, pi, n + 1).
    std::vector<double> w(n);
    const double step = 2.0 * M_PI / n;
    for (int i = 0; i < n; ++i) w[i] = 0.5 + 0.5 * std::cos(i * step + -M_PI);
    return w;
}

Stft::Stft(const float *y, int64_t n, int n_fft, int hop, bool rectangular, bool reflect)
    : y_(y), n_(n), frames_(1 + n / hop), n_fft_(n_fft), hop_(hop),
      reflect_(reflect),
      window_(rectangular ? std::vector<double>(n_fft, 1.0) : hann(n_fft)), buf_(n_fft),
      plan_(new RPlanD(n_fft)) {}

Stft::~Stft() { delete static_cast<RPlanD *>(plan_); }

void Stft::column(int64_t k, cf *out) {
    const int bins = n_fft_ / 2 + 1;
    if (k >= frames_) {
        std::fill(out, out + bins, cf(0.0f, 0.0f));
        return;
    }
    const int64_t first = k * hop_ - n_fft_ / 2;
    for (int i = 0; i < n_fft_; ++i) {
        int64_t p = first + i;
        if (reflect_) {
            if (n_ == 1) {
                p = 0;
            } else if (p < 0 || p >= n_) {
                const int64_t period = 2 * (n_ - 1);
                p = (p % period + period) % period;
                p = std::min(p, period - p);
            }
            buf_[i] = static_cast<float>(window_[i]) * y_[p];
        } else {
            const double v = (p >= 0 && p < n_) ? static_cast<double>(y_[p]) : 0.0;
            buf_[i] = window_[i] * v;
        }
    }
    static_cast<RPlanD *>(plan_)->exec(buf_.data(), 1.0, true);
    // FFTPACK order R0, R1, I1, ..., R(n/2) -> complex64, as numpy.fft.rfft unpacks it.
    out[0] = cf(static_cast<float>(buf_[0]), 0.0f);
    for (int b = 1; b < bins - 1; ++b)
        out[b] = cf(static_cast<float>(buf_[2 * b - 1]), static_cast<float>(buf_[2 * b]));
    out[bins - 1] = cf(static_cast<float>(buf_[n_fft_ - 1]), 0.0f);
}

namespace {

struct Column {
    int64_t index = -1;
    std::vector<float> mag, phase;
};

void load(Stft &st, int64_t k, std::vector<cf> &tmp, Column &c) {
    st.column(k, tmp.data());
    for (size_t b = 0; b < tmp.size(); ++b) {
        c.mag[b] = std::hypot(tmp[b].real(), tmp[b].imag());
        c.phase[b] = std::atan2(tmp[b].imag(), tmp[b].real());
    }
    c.index = k;
}

}  // namespace

std::vector<float> time_stretch(const float *y, int64_t n, double rate, int n_fft, int hop) {
    if (!(rate > 0)) throw std::invalid_argument("rate must be a positive number");
    Stft st(y, n, n_fft, hop);
    const int bins = st.bins();
    const int64_t frames = st.frames();

    // phase_vocoder: time_steps = np.arange(0, frames, rate); istft(length=round(n / rate)).
    const int64_t steps = static_cast<int64_t>(std::ceil(static_cast<double>(frames) / rate));
    const int64_t length = static_cast<int64_t>(std::nearbyint(static_cast<double>(n) / rate));
    if (length <= 0) return {};
    const double padded = static_cast<double>(length) + 2 * (n_fft / 2);
    const int64_t n_frames = std::min<int64_t>(steps, static_cast<int64_t>(std::ceil(padded / hop)));

    // phi_advance = hop * np.fft.rfftfreq(n_fft, d=1 / (2 pi)).
    std::vector<double> phi(bins);
    const double val = 1.0 / (n_fft * (1.0 / (2 * M_PI)));
    for (int b = 0; b < bins; ++b) phi[b] = hop * (b * val);

    std::vector<cf> tmp(bins);
    Column c0{-1, std::vector<float>(bins), std::vector<float>(bins)};
    Column c1{-1, std::vector<float>(bins), std::vector<float>(bins)};
    load(st, 0, tmp, c0);
    std::vector<float> phase_acc = c0.phase;  // float32, as np.angle(complex64)

    const std::vector<double> window = hann(n_fft);
    const int64_t total = n_fft / 2 + length;  // padded coordinates kept by istft
    std::vector<float> acc(total, 0.0f);
    std::vector<float> spec(n_fft), wss(n_fft + hop * (n_frames - 1), 0.0f);
    RPlanF iplan(n_fft);
    const float fct = 1.0f / n_fft;
    const double two_pi = 2.0 * M_PI;

    for (int64_t t = 0; t < n_frames; ++t) {
        const double step = t * rate;
        const auto a = static_cast<int64_t>(step);
        if (c0.index != a) {
            if (c1.index == a) std::swap(c0, c1);
            else load(st, a, tmp, c0);
        }
        if (c1.index != a + 1) load(st, a + 1, tmp, c1);
        const double alpha = std::fmod(step, 1.0);

        // d_stretch[:, t] = phasor(phase_acc) * mag, stored complex64; written straight into the
        // FFTPACK buffer of irfft (R0, R1, I1, ..., R(n/2)).
        for (int b = 0; b < bins; ++b) {
            const double mag = (1.0 - alpha) * c0.mag[b] + alpha * c1.mag[b];
            const float re = static_cast<float>(static_cast<double>(std::cos(phase_acc[b])) * mag);
            const float im = static_cast<float>(static_cast<double>(std::sin(phase_acc[b])) * mag);
            if (b == 0) spec[0] = re;
            else if (b == bins - 1) spec[n_fft - 1] = re;
            else {
                spec[2 * b - 1] = re;
                spec[2 * b] = im;
            }
            double dphase = static_cast<double>(c1.phase[b] - c0.phase[b]) - phi[b];
            dphase = dphase - two_pi * std::nearbyint(dphase / two_pi);
            phase_acc[b] = static_cast<float>(static_cast<double>(phase_acc[b]) + (phi[b] + dphase));
        }

        // istft: float32 irfft, float64 window, overlap-add into float32.
        iplan.exec(spec.data(), fct, false);
        const int64_t base = t * hop;
        for (int i = 0; i < n_fft && base + i < total; ++i)
            acc[base + i] = static_cast<float>(static_cast<double>(acc[base + i]) + window[i] * spec[i]);
        for (int i = 0; i < n_fft; ++i)
            wss[base + i] = static_cast<float>(static_cast<double>(wss[base + i]) + window[i] * window[i]);
    }

    std::vector<float> out(length);
    const float tiny = std::numeric_limits<float>::min();
    const int64_t wn = static_cast<int64_t>(wss.size());
    for (int64_t i = 0; i < length; ++i) {
        const int64_t p = i + n_fft / 2;
        float v = acc[p];
        const float w = p < wn ? wss[p] : 0.0f;
        if (w > tiny) v /= w;
        out[i] = v;
    }
    return out;
}

std::vector<float> resample(const float *in, int64_t frames, int channels, double in_rate, double out_rate,
                            unsigned long quality) {
    if (in_rate <= 0 || out_rate <= 0) throw std::invalid_argument("Sample rate should be over 0");
    if (channels < 1) throw std::invalid_argument("channels must be at least 1");
    if (in_rate == out_rate) return std::vector<float>(in, in + frames * channels);

    soxr_error_t err = nullptr;
    const soxr_io_spec_t io = soxr_io_spec(SOXR_FLOAT32_I, SOXR_FLOAT32_I);
    const soxr_quality_spec_t q = soxr_quality_spec(quality, 0);
    soxr_t s = soxr_create(in_rate, out_rate, channels, &err, &io, &q, nullptr);
    if (err) throw std::runtime_error(err);

    const size_t ilen = static_cast<size_t>(frames);
    const size_t olen = static_cast<size_t>(ilen * out_rate / in_rate + 1);
    const auto div_len = static_cast<size_t>(std::max(1000., 48000 * in_rate / out_rate));
    std::vector<float> out(olen * channels, 0.0f);
    size_t pos = 0, done = 0;
    for (size_t idx = 0; idx < ilen && !err; idx += div_len) {
        err = soxr_process(s, in + idx * channels, std::min(div_len, ilen - idx), nullptr,
                           out.data() + pos * channels, olen - pos, &done);
        pos += done;
    }
    if (!err) {
        err = soxr_process(s, nullptr, 0, nullptr, out.data() + pos * channels, olen - pos, &done);
        pos += done;
    }
    soxr_delete(s);
    if (err) throw std::runtime_error(err);
    out.resize(pos * channels);
    return out;
}

std::vector<float> pitch_shift(const float *y, int64_t n, double sr, double n_steps) {
    const double rate = std::pow(2.0, -n_steps / 12);
    std::vector<float> stretched = time_stretch(y, n, rate, 2048, 512);
    // librosa.resample(orig_sr=sr / rate, target_sr=sr, res_type="soxr_hq"), fixed to ceil(len * ratio).
    const double orig_sr = sr / rate;
    const double ratio = sr / orig_sr;
    const auto n_samples = static_cast<int64_t>(std::ceil(static_cast<double>(stretched.size()) * ratio));
    std::vector<float> shifted =
        stretched.empty() ? std::vector<float>{}
                          : resample(stretched.data(), static_cast<int64_t>(stretched.size()), 1, orig_sr, sr,
                                     SOXR_HQ);
    shifted.resize(static_cast<size_t>(n_samples), 0.0f);
    shifted.resize(static_cast<size_t>(n), 0.0f);
    return shifted;
}

std::vector<float> power_spectrogram(const float *y, int64_t n, int n_fft, int hop, int64_t *frames) {
    Stft st(y, n, n_fft, hop);
    const int bins = st.bins();
    *frames = st.frames();
    std::vector<float> S(static_cast<size_t>(bins) * *frames);
    std::vector<cf> col(bins);
    for (int64_t t = 0; t < *frames; ++t) {
        st.column(t, col.data());
        for (int b = 0; b < bins; ++b) {
            const float m = std::hypot(col[b].real(), col[b].imag());
            S[b * *frames + t] = m * m;
        }
    }
    return S;
}

}  // namespace bsdsp
