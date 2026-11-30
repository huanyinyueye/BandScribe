/* bsdsp: the DSP BandScribe used to get from librosa 0.11 and python-soxr 1.1, as a C ABI.
 *
 * Every function returns a negative value on error; bsdsp_error() then describes it.
 * Signals are float32. Matrices are row-major [row][frame].
 */
#pragma once
#include <stdint.h>

#ifdef _WIN32
#  ifdef BSDSP_BUILD
#    define BSDSP_API __declspec(dllexport)
#  else
#    define BSDSP_API __declspec(dllimport)
#  endif
#else
#  define BSDSP_API __attribute__((visibility("default")))
#endif

#ifdef __cplusplus
extern "C" {
#endif

/* Message for the last failed call on this thread. */
BSDSP_API const char *bsdsp_error(void);
BSDSP_API int32_t bsdsp_error_copy(char *out, int32_t capacity);

/* Output capacity soxr.resample() allocates: frames * out_rate / in_rate + 1. */
BSDSP_API int64_t bsdsp_resample_capacity(int64_t frames, double in_rate, double out_rate);

/* soxr.resample(x, in_rate, out_rate, quality) on interleaved [frame][channel] input.
 * quality is the libsoxr recipe: 0 QQ, 1 LQ, 2 MQ, 4 HQ, 6 VHQ. Returns frames written. */
BSDSP_API int64_t bsdsp_resample(const float *in, int64_t frames, int32_t channels, double in_rate,
                                 double out_rate, int32_t quality, float *out, int64_t out_capacity);

/* librosa.effects.pitch_shift(y, sr=sr, n_steps=n_steps) with its defaults
 * (n_fft 2048, hop 512, soxr_hq). out has n samples. */
BSDSP_API int32_t bsdsp_pitch_shift(const float *y, int64_t n, double sr, double n_steps, float *out);

/* Frames of a centred STFT: 1 + n / hop. */
BSDSP_API int64_t bsdsp_stft_frames(int64_t n, int32_t hop);

/* librosa.feature.melspectrogram(y=y, sr=sr, n_fft=n_fft, hop_length=hop, n_mels=n_mels).
 * out is [n_mels][bsdsp_stft_frames(n, hop)]. */
BSDSP_API int32_t bsdsp_melspectrogram(const float *y, int64_t n, double sr, int32_t n_fft, int32_t hop,
                                       int32_t n_mels, float *out);

BSDSP_API int32_t bsdsp_beat_log_mel(const float *y, int64_t n, float *out);

/* librosa.feature.chroma_stft(y=y, sr=sr, n_fft=n_fft, hop_length=hop), tuning estimated.
 * out is [12][bsdsp_stft_frames(n, hop)]. */
BSDSP_API int32_t bsdsp_chroma_stft(const float *y, int64_t n, double sr, int32_t n_fft, int32_t hop,
                                    float *out);

/* librosa.feature.chroma_cqt defaults, with configurable hop. Output is [12][1+n/hop]. */
BSDSP_API int32_t bsdsp_chroma_cqt(const float *y, int64_t n, double sr, int32_t hop, float *out);

BSDSP_API int32_t bsdsp_subroformer_open(const uint16_t *filters, int64_t length, void **handle);
BSDSP_API void bsdsp_subroformer_close(void *handle);
BSDSP_API int32_t bsdsp_subroformer_features(const void *handle, const float *stereo, float *features);
BSDSP_API int32_t bsdsp_subroformer_synthesize(const void *handle, const float *features,
                                             const float *mask, float *stereo);
BSDSP_API int32_t bsdsp_scnet_features(const float *stereo, float *features);
BSDSP_API int32_t bsdsp_scnet_synthesize(const float *spectrum, float *stereo);

#ifdef __cplusplus
}
#endif
