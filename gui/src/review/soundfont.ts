// Playback SoundFont: the downloaded GeneralUser GS bank when present, else alphaTab's bundled Sonivox.
import { json, request } from '../shared/api';

export const BUNDLED_SOUNDFONT = '/soundfont/sonivox.sf2';
export const DOWNLOADED_SOUNDFONT = '/api/soundfont/file';

export type SoundFontStatus = {
  ready: boolean; downloading: boolean; received: number; total: number; error?: string;
};

export const soundFontApi = {
  status: (signal?: AbortSignal) => request<SoundFontStatus>('/api/soundfont', { signal }),
  download: (signal?: AbortSignal) => request<SoundFontStatus>('/api/soundfont/download', { ...json({}), signal }),
};

/** The SoundFont URL alphaTab should load. Falls back to the bundled bank when the status call fails. */
export async function soundFontUrl(signal?: AbortSignal): Promise<string> {
  try {
    return (await soundFontApi.status(signal)).ready ? DOWNLOADED_SOUNDFONT : BUNDLED_SOUNDFONT;
  } catch {
    return BUNDLED_SOUNDFONT;
  }
}

/** Starts (or joins) the download and reports progress until it is ready or fails. */
export async function downloadSoundFont(onStatus: (status: SoundFontStatus) => void, signal?: AbortSignal): Promise<SoundFontStatus> {
  let status = await soundFontApi.download(signal);
  onStatus(status);
  while (status.downloading) {
    await new Promise<void>((resolve, reject) => {
      const timer = window.setTimeout(resolve, 400);
      signal?.addEventListener('abort', () => { window.clearTimeout(timer); reject(signal.reason); }, { once: true });
    });
    status = await soundFontApi.status(signal);
    onStatus(status);
  }
  return status;
}

type SoundFontPlayer = { loadSoundFont(data: unknown, append?: boolean): boolean };

/** Swaps an AlphaTabApi created with BUNDLED_SOUNDFONT to the downloaded bank once it is available. */
export function applyDownloadedSoundFont(api: SoundFontPlayer, signal?: AbortSignal): void {
  void soundFontUrl(signal).then((url) => {
    if (url !== BUNDLED_SOUNDFONT && !signal?.aborted) api.loadSoundFont(url, false);
  });
}
