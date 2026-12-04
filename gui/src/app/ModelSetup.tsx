import { useEffect, useRef, useState } from 'react';
import { api, ModelSetup as Setup, SetupModel } from '../shared/api';
import { I } from '../shared/icons';
import { Hint } from '../shared/Hint';
import { useAdvanced } from '../shared/show';
import { Key, t } from '../shared/i18n';

function formatSize(bytes: number): string {
  return bytes >= 1e9 ? `${(bytes / 1e9).toFixed(2)} GB` : `${(bytes / 1e6).toFixed(1)} MB`;
}

const PROFILE_KEYS: Record<string, Key> = {
  lightweight: 'app.profileLightweight', balanced: 'app.profileBalanced', quality: 'app.profileQuality',
};

export const profileName = (profile: string) => (PROFILE_KEYS[profile] ? t(PROFILE_KEYS[profile]) : profile);

export function ModelSetup({ busy, defaultProfile }: {
  busy: boolean; defaultProfile: string; onImport?: () => void;
}) {
  const advanced = useAdvanced();
  const [profile, setProfile] = useState(defaultProfile);
  const [setup, setSetup] = useState<Setup | null>(null);
  const [active, setActive] = useState<string | null>(null);
  const [verified, setVerified] = useState<string[]>([]);
  const [attempt, setAttempt] = useState(0);
  const [notice, setNotice] = useState('');
  const [error, setError] = useState('');
  const request = useRef<AbortController | null>(null);

  useEffect(() => {
    const initial = new AbortController();
    setSetup(null);
    setError('');
    setNotice('');
    api.modelSetup(profile, initial.signal).then((summary) => {
      if (!initial.signal.aborted) setSetup(summary);
    }).catch((failure) => {
      if (!initial.signal.aborted) setError(t('app.setupReadFailed', { error: failure.message }));
    });
    return () => {
      initial.abort();
      request.current?.abort();
    };
  }, [profile, attempt]);

  const prepare = async (models: SetupModel[]) => {
    if (request.current || busy) return;
    const controller = new AbortController();
    request.current = controller;
    setError('');
    setNotice('');
    let name = '';
    try {
      for (const model of models) {
        name = model.name;
        setActive(model.id);
        const updated = await api.prepareModel(model.id, profile, controller.signal);
        setSetup(updated);
        setVerified((recent) => [...recent, model.id]);
      }
      setNotice(models.some((model) => model.gated) ? t('app.optionalInstalled') : t('app.coreInstalled'));
    } catch (failure) {
      if (controller.signal.aborted) {
        setNotice(t('app.setupStopped'));
      } else {
        const detail = failure instanceof Error ? failure.message : String(failure);
        if (detail.includes('accept the model licence')) {
          setError(t('app.muscriptorLicense'));
        } else {
          setError(t('app.prepareFailed', { name, error: detail }));
        }
      }
    } finally {
      request.current = null;
      setActive(null);
    }
  };

  const essential = setup?.models.filter((model) => !model.gated) ?? [];
  const optional = setup?.models.filter((model) => model.gated) ?? [];
  const pending = essential.filter((model) => !model.cached || !verified.includes(model.id));
  const missing = essential.filter((model) => !model.cached);
  const missingBytes = missing.reduce((total, model) => total + model.download_bytes, 0);
  const activeModel = setup?.models.find((model) => model.id === active);
  const ready = pending.length === 0;
  const status = (model: SetupModel) => active === model.id ? t('app.modelPreparing')
    : !model.cached ? t('app.modelPending') : verified.includes(model.id) ? t('app.modelInstalled') : t('app.modelDownloaded');

  return (
    <>
      <div className="view-h">
        <h1>{t('app.models')}</h1>
        {setup && <Hint text={t(setup.device.backend === 'cpu' ? 'app.setupCpu' : 'app.setupGpu',
          { name: setup.device.description || setup.device.name })} />}
      </div>
      <section className="sec setup-section">
        {setup ? (
          <>
            <div className="file-row">
              {ready ? <I.ok className="good" /> : <I.download />}
              <span>{t('app.setupStatus', { mode: profileName(setup.profile), count: essential.length,
                state: missing.length > 0 ? t('app.setupNeed', { size: formatSize(missingBytes) }) : ready ? t('app.setupReady') : t('app.setupDownloaded') })}</span>
              <span className="spacer" />
              {!ready && !active && <button className="btn primary" disabled={busy} onClick={() => void prepare(pending)}>
                <I.download />{missing.length ? t('app.setupDownload') : t('app.setupPrepare')}
              </button>}
              {active && <button className="tbtn" onClick={() => request.current?.abort()} aria-label={t('app.setupStop')} title={t('app.setupStop')}><I.stop /></button>}
            </div>
            {activeModel && <p className="note" role="status">{t('app.setupWorking', { name: activeModel.name })}</p>}
            {busy && <p className="note">{t('app.setupBusy')}</p>}
            <div className="file-row">
              <I.folder />
              <span className="model-path" title={t('app.modelFolder')}>{setup.cache}</span>
              <Hint text={t('app.modelFolderTip')} />
              <span className="spacer" />
              <button className="tbtn" aria-label={t('app.openModelFolder')} title={t('app.openModelFolder')}
                onClick={() => void api.openModelFolder().catch((failure) => setError(failure.message))}><I.folder /></button>
            </div>
          </>
        ) : !error && <p role="status">{t('app.setupLoading')}</p>}
        {notice && <p className="note good" role="status"><I.ok />{notice}</p>}
        {error && <p className="msg bad" role="alert"><I.error />{error}</p>}
        {!setup && error && <button className="btn" onClick={() => setAttempt((previous) => previous + 1)}>{t('app.setupReload')}</button>}
      </section>
      {advanced && <details className="sec setup-section">
        <summary>{t('app.otherModes')}</summary>
        <label className="field"><span>{t('app.modeToPrepare')}</span>
          <select value={profile} disabled={!!active} onChange={(event) => setProfile(event.target.value)}>
            {Object.keys(PROFILE_KEYS).map((id) =>
              <option key={id} value={id}>{id === defaultProfile ? t('app.recommended', { name: profileName(id) }) : profileName(id)}</option>)}
          </select>
        </label>
        {profile !== defaultProfile && <p>{t('app.useModeHint', { mode: profileName(profile) })}</p>}
        {setup && (
          <>
            <ul className="list setup-list">
              {essential.map((model) => (
                <li key={model.id}><span>{model.name}</span><span className="muted">{formatSize(model.bytes)}</span>
                  <span>{status(model)}</span></li>
              ))}
            </ul>
            {optional.length > 0 && (
              <>
                <h2>{t('app.optionalModels')}</h2>
                <p>{t('app.optionalIntro')}</p>
                {optional.map((model) => (
                  <div className="actions" key={model.id}>
                    <button className="btn" disabled={!!active || busy} onClick={() => void prepare([model])}>
                      <I.download />{model.cached ? t('app.verifyModel', { name: model.name }) : t('app.downloadModel', { name: model.name, size: formatSize(model.download_bytes) })}
                    </button>
                    <span>{status(model)}</span>
                  </div>
                ))}
                <p className="note">
                  <a href="https://huggingface.co/MuScriptor/muscriptor-medium" target="_blank" rel="noreferrer">{t('app.requestAccess')}</a>
                  <a href="https://huggingface.co/docs/hub/security-tokens" target="_blank" rel="noreferrer">{t('app.tokenHelp')}</a>
                </p>
              </>
            )}
          </>
        )}
      </details>}
    </>
  );
}
