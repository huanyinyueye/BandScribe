// Mel and chroma filter banks and tuning estimation (librosa.filters, librosa.core.pitch).
#include <algorithm>
#include <cmath>
#include <limits>

#include "dsp.h"

namespace bsdsp {

namespace {

const double kFSp = 200.0 / 3;
const double kMinLogHz = 1000.0;
const double kMinLogMel = kMinLogHz / kFSp;
const double kLogStep = std::log(6.4) / 27.0;

double hz_to_mel(double f) {
    return f >= kMinLogHz ? kMinLogMel + std::log(f / kMinLogHz) / kLogStep : f / kFSp;
}

double mel_to_hz(double m) {
    return m >= kMinLogMel ? kMinLogHz * std::exp(kLogStep * (m - kMinLogMel)) : kFSp * m;
}

// np.linspace(start, stop, num): i * step + start, last element exactly stop.
std::vector<double> linspace(double start, double stop, int num, bool endpoint = true) {
    std::vector<double> v(num);
    const double step = (stop - start) / (endpoint ? num - 1 : num);
    for (int i = 0; i < num; ++i) v[i] = i * step + start;
    if (endpoint && num > 1) v[num - 1] = stop;
    return v;
}

// np.fft.rfftfreq(n_fft, d=1 / sr).
std::vector<double> fft_frequencies(double sr, int n_fft) {
    std::vector<double> f(n_fft / 2 + 1);
    const double val = 1.0 / (n_fft * (1.0 / sr));
    for (size_t k = 0; k < f.size(); ++k) f[k] = static_cast<double>(k) * val;
    return f;
}

// numpy float remainder (sign of the divisor).
double py_mod(double a, double b) {
    double m = std::fmod(a, b);
    if (m != 0 && ((b < 0) != (m < 0))) m += b;
    return m;
}

}  // namespace

std::vector<float> mel_filter(double sr, int n_fft, int n_mels, double low, double high,
                              bool slaney_norm) {
    const int bins = n_fft / 2 + 1;
    const std::vector<double> fft_f = fft_frequencies(sr, n_fft);
    std::vector<double> mel_f = linspace(hz_to_mel(low), hz_to_mel(high > 0 ? high : sr / 2), n_mels + 2);
    for (double &m : mel_f) m = mel_to_hz(m);

    std::vector<float> w(static_cast<size_t>(n_mels) * bins);
    for (int i = 0; i < n_mels; ++i) {
        const double fd0 = mel_f[i + 1] - mel_f[i], fd1 = mel_f[i + 2] - mel_f[i + 1];
        const double enorm = slaney_norm ? 2.0 / (mel_f[i + 2] - mel_f[i]) : 1.0;
        for (int k = 0; k < bins; ++k) {
            const double lower = -(mel_f[i] - fft_f[k]) / fd0;
            const double upper = (mel_f[i + 2] - fft_f[k]) / fd1;
            const auto v = static_cast<float>(std::max(0.0, std::min(lower, upper)));
            w[i * bins + k] = static_cast<float>(static_cast<double>(v) * enorm);
        }
    }
    return w;
}

std::vector<float> chroma_filter(double sr, int n_fft, double tuning, int n_chroma) {
    const double a440 = 440.0 * std::pow(2.0, tuning / n_chroma);
    const std::vector<double> freqs = linspace(0, sr, n_fft, false);
    std::vector<double> frqbins(n_fft);
    for (int k = 1; k < n_fft; ++k) frqbins[k] = n_chroma * std::log2(freqs[k] / (a440 / 16));
    frqbins[0] = frqbins[1] - 1.5 * n_chroma;
    std::vector<double> width(n_fft, 1.0);
    for (int k = 0; k + 1 < n_fft; ++k) width[k] = std::max(frqbins[k + 1] - frqbins[k], 1.0);

    const double half = std::nearbyint(static_cast<double>(n_chroma) / 2);
    std::vector<double> wts(static_cast<size_t>(n_chroma) * n_fft);
    for (int k = 0; k < n_fft; ++k) {
        double norm = 0;
        for (int c = 0; c < n_chroma; ++c) {
            const double d = py_mod(frqbins[k] - c + half + 10 * n_chroma, n_chroma) - half;
            const double x = 2 * d / width[k];
            const double v = std::exp(-0.5 * (x * x));
            wts[c * n_fft + k] = v;
            norm += v * v;
        }
        norm = std::pow(norm, 1.0 / 2);
        if (norm < std::numeric_limits<double>::min()) norm = 1.0;
        const double oct = (frqbins[k] / n_chroma - 5.0) / 2;
        const double scale = std::exp(-0.5 * (oct * oct));
        for (int c = 0; c < n_chroma; ++c) wts[c * n_fft + k] = wts[c * n_fft + k] / norm * scale;
    }

    // base_c: np.roll(wts, -3 * (n_chroma // 12), axis=0), then keep 1 + n_fft / 2 bins.
    const int bins = n_fft / 2 + 1;
    const int shift = 3 * (n_chroma / 12);
    std::vector<float> out(static_cast<size_t>(n_chroma) * bins);
    for (int c = 0; c < n_chroma; ++c) {
        const int src = (c + shift) % n_chroma;
        for (int k = 0; k < bins; ++k) out[c * bins + k] = static_cast<float>(wts[src * n_fft + k]);
    }
    return out;
}

double estimate_tuning(const std::vector<float> &S, int bins, int64_t frames, double sr,
                       int bins_per_octave) {
    const int n_fft = 2 * (bins - 1);
    const double fmin = 150.0, fmax = std::min(4000.0, sr / 2);
    const std::vector<double> fft_f = fft_frequencies(sr, n_fft);
    auto at = [&](int b, int64_t t) { return S[b * frames + t]; };

    // piptrack, one frame at a time.
    std::vector<float> pitches, mags;
    std::vector<float> thr(bins);
    for (int64_t t = 0; t < frames; ++t) {
        float mx = at(0, t);
        for (int b = 1; b < bins; ++b) mx = std::max(mx, at(b, t));
        const float ref = 0.1f * mx;
        for (int b = 0; b < bins; ++b) thr[b] = at(b, t) > ref ? at(b, t) : 0.0f;
        for (int b = 1; b < bins; ++b) {
            const bool peak = b == bins - 1 ? thr[b] > thr[b - 1] : (thr[b] > thr[b - 1] && thr[b] >= thr[b + 1]);
            if (!peak || !(fmin <= fft_f[b] && fft_f[b] < fmax)) continue;
            float shift = 0.0f, avg;
            if (b == bins - 1) {
                avg = at(b, t) - at(b - 1, t);
            } else {
                const float x0 = at(b, t), xm = at(b - 1, t), xp = at(b + 1, t);
                avg = (xp - xm) / 2.0f;
                // librosa's numba stencil: float32 sums promoted to float64 by the integer factors.
                const double a = static_cast<double>(xp + xm) - 2.0 * x0;
                const double bb = static_cast<double>(xp - xm) / 2.0;
                shift = std::fabs(bb) >= std::fabs(a) ? 0.0f : static_cast<float>(-bb / a);
            }
            const float dskew = 0.5f * avg * shift;
            pitches.push_back(static_cast<float>((b + static_cast<double>(shift)) * sr / n_fft));
            mags.push_back(at(b, t) + dskew);
        }
    }

    // estimate_tuning: keep peaks at or above the median magnitude of all pitched peaks.
    std::vector<float> freqs;
    std::vector<float> sorted;
    for (size_t i = 0; i < pitches.size(); ++i)
        if (pitches[i] > 0) sorted.push_back(mags[i]);
    if (!sorted.empty()) {
        const size_t m = sorted.size() / 2;
        std::nth_element(sorted.begin(), sorted.begin() + m, sorted.end());
        float threshold = sorted[m];
        if (sorted.size() % 2 == 0) {
            const float lo = *std::max_element(sorted.begin(), sorted.begin() + m);
            threshold = (lo + threshold) / 2.0f;
        }
        for (size_t i = 0; i < pitches.size(); ++i)
            if (pitches[i] > 0 && mags[i] >= threshold) freqs.push_back(pitches[i]);
    }
    if (freqs.empty()) return 0.0;

    // pitch_tuning: histogram of float32 residuals over np.linspace(-0.5, 0.5, 101).
    std::vector<double> residual;
    residual.reserve(freqs.size());
    for (float f : freqs) {
        float r = std::fmod(bins_per_octave * std::log2(f / 27.5f), 1.0f);
        if (r < 0) r += 1.0f;
        if (r >= 0.5f) r -= 1.0f;
        residual.push_back(r);
    }
    std::sort(residual.begin(), residual.end());
    const std::vector<double> edges = linspace(-0.5, 0.5, 101);
    int best = 0;
    int64_t best_count = -1;
    for (int i = 0; i + 1 < static_cast<int>(edges.size()); ++i) {
        const auto lo = std::lower_bound(residual.begin(), residual.end(), edges[i]);
        const auto hi = i + 2 == static_cast<int>(edges.size())
                            ? std::upper_bound(residual.begin(), residual.end(), edges[i + 1])
                            : std::lower_bound(residual.begin(), residual.end(), edges[i + 1]);
        const int64_t count = hi - lo;
        if (count > best_count) {
            best_count = count;
            best = i;
        }
    }
    return edges[best];
}

}  // namespace bsdsp
