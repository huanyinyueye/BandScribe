// Internal DSP routines. Each one mirrors a librosa 0.11 / python-soxr 1.1 function, including the
// float32 / float64 mix numpy 2 uses, so results stay within float32 rounding of the Python originals.
// librosa is ISC-licensed (c) 2013--2023 librosa development team; see native/bsdsp/README.md.
#pragma once
#include <complex>
#include <cstdint>
#include <vector>

namespace bsdsp {

using cf = std::complex<float>;

// scipy.signal.get_window("hann", n, fftbins=True), float64.
std::vector<double> hann(int n);

// Columns of librosa.stft(y, n_fft, hop, center=True, pad_mode="constant"), computed on demand.
class Stft {
public:
    Stft(const float *y, int64_t n, int n_fft, int hop, bool rectangular = false, bool reflect = false);
    ~Stft();
    Stft(const Stft &) = delete;
    Stft &operator=(const Stft &) = delete;
    int64_t frames() const { return frames_; }
    int bins() const { return n_fft_ / 2 + 1; }
    // Column k as complex64; columns at or past frames() are zero.
    void column(int64_t k, cf *out);

private:
    const float *y_;
    int64_t n_, frames_;
    int n_fft_, hop_;
    bool reflect_;
    std::vector<double> window_, buf_;
    void *plan_;
};

// librosa.effects.time_stretch(y, rate=rate), float32 in and out.
std::vector<float> time_stretch(const float *y, int64_t n, double rate, int n_fft, int hop);

// soxr.resample() on interleaved float32 [frame][channel]; returns interleaved output.
std::vector<float> resample(const float *in, int64_t frames, int channels, double in_rate, double out_rate,
                            unsigned long quality);

// librosa.effects.pitch_shift(y, sr=sr, n_steps=n_steps), n samples out.
std::vector<float> pitch_shift(const float *y, int64_t n, double sr, double n_steps);

// abs(librosa.stft(y, n_fft, hop)) ** 2 as float32, [bin][frame].
std::vector<float> power_spectrogram(const float *y, int64_t n, int n_fft, int hop, int64_t *frames);

// librosa.filters.mel(sr, n_fft, n_mels) (Slaney scale and norm), float32 [mel][bin].
std::vector<float> mel_filter(double sr, int n_fft, int n_mels, double low = 0,
                              double high = 0, bool slaney_norm = true);

// librosa.filters.chroma(sr, n_fft, tuning, n_chroma), float32 [chroma][bin].
std::vector<float> chroma_filter(double sr, int n_fft, double tuning, int n_chroma);

// librosa.estimate_tuning(S=S, sr=sr, bins_per_octave=12) on a power spectrogram [bin][frame].
double estimate_tuning(const std::vector<float> &S, int bins, int64_t frames, double sr,
                       int bins_per_octave = 12);

void chroma_cqt(const float *y, int64_t n, double sr, int hop, float *out);

class SubRoformer;
SubRoformer *open_subroformer(const uint16_t *filters, int64_t length);
void close_subroformer(SubRoformer *model);
void subroformer_features(const SubRoformer &model, const float *stereo, float *features);
void subroformer_synthesize(const SubRoformer &model, const float *features, const float *mask,
                           float *stereo);
void scnet_features(const float *stereo, float *features);
void scnet_synthesize(const float *spectrum, float *stereo);

}  // namespace bsdsp
