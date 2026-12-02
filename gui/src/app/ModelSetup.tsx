import { useEffect, useRef, useState } from 'react';
import { api, ModelSetup as Setup, SetupModel } from '../shared/api';
import { I } from '../shared/icons';

function formatSize(bytes: number): string {
  return bytes >= 1e9 ? `${(bytes / 1e9).toFixed(2)} GB` : `${(bytes / 1e6).toFixed(1)} MB`;
}

export const PROFILE_NAMES: Record<string, string> = {
  lightweight: '輕量', balanced: '標準', quality: '高精度',
};

export function ModelSetup({ busy, defaultProfile, onImport }: {
  busy: boolean; defaultProfile: string; onImport: () => void;
}) {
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
      if (!initial.signal.aborted) setError(`無法讀取模型狀態。${failure.message}`);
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
      setNotice(models.some((model) => model.gated) ? '選用模型已安裝。' : '基本模型已安裝，可以開始轉譜。');
    } catch (failure) {
      if (controller.signal.aborted) {
        setNotice('已停止準備。已完成的模型會保留。');
      } else {
        const detail = failure instanceof Error ? failure.message : String(failure);
        if (detail.includes('accept the model licence')) {
          setError('MuScriptor 需要 Hugging Face 模型授權及讀取權杖。你可以先用基本模型開始轉譜。');
        } else {
          setError(`${name} 準備失敗。請確認網路及模型資料夾所在磁碟的可用空間，再按一次下載。${detail}`);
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
  const status = (model: SetupModel) => active === model.id ? '準備中…'
    : !model.cached ? '待下載' : verified.includes(model.id) ? '已安裝' : '已下載';

  return (
    <>
      <div className="view-h"><h1>音訊模型</h1></div>
      <section className="sec setup-section">
        {setup ? (
          <>
            <h2>{profile === defaultProfile ? '建議使用' : '準備'}{PROFILE_NAMES[profile]}模式</h2>
            {setup.device.backend === 'cpu' ? (
              <p>已偵測到 CPU（{setup.device.description || setup.device.name}）。使用輕量模式即可在 CPU 上完成轉譜，長音檔可能需要較久。</p>
            ) : (
              <p>已偵測到可用的 CUDA 顯示卡（{setup.device.description || setup.device.name}）。標準模式使用單一分離模型。</p>
            )}
            <p>{PROFILE_NAMES[setup.profile]}模式的 {essential.length} 個基本模型免註冊。
              {missing.length > 0 ? `還需下載 ${formatSize(missingBytes)}。` : ready ? '已全部安裝。' : '已全部下載，轉譜時會自動驗證並準備。'}
            </p>
            <p>也可以直接匯入音檔並按「開始轉譜」，程式會自動下載、安裝模型，再繼續轉譜。</p>
            <div className="actions">
              {!ready && <button className={`btn${missing.length ? ' primary' : ''}`} disabled={!!active || busy}
                onClick={() => void prepare(pending)}>
                <I.download />{missing.length ? '下載並安裝基本模型' : '驗證並準備基本模型'}
              </button>}
              {active && <button className="btn" onClick={() => request.current?.abort()}>停止準備</button>}
              <button className={`btn${missing.length ? '' : ' primary'}`} disabled={!!active} onClick={onImport}>
                前往音檔轉譜
              </button>
            </div>
            {activeModel && <p className="note" role="status">正在下載、驗證或安裝 {activeModel.name}…</p>}
            {busy && <p className="note">請等目前的轉譜完成，再準備模型。</p>}
          </>
        ) : !error && <p role="status">正在讀取模型狀態…</p>}
        {notice && <p className="note good" role="status"><I.ok />{notice}</p>}
        {error && <p className="msg bad" role="alert"><I.error />{error}</p>}
        {!setup && error && <button className="btn" onClick={() => setAttempt((previous) => previous + 1)}>重新讀取</button>}
      </section>
      {setup && (
        <section className="sec setup-section">
          <h2>模型資料夾</h2>
          <p>下載的模型會自動放到這裡。</p>
          <p className="model-path">{setup.cache}</p>
          <button className="btn" onClick={() => void api.openModelFolder().catch((failure) => setError(failure.message))}>
            <I.folder />開啟模型資料夾
          </button>
        </section>
      )}
      <details className="sec setup-section">
        <summary>其他模式與模型明細</summary>
        <label className="field"><span>要準備的模式</span>
          <select value={profile} disabled={!!active} onChange={(event) => setProfile(event.target.value)}>
            {Object.entries(PROFILE_NAMES).map(([id, name]) =>
              <option key={id} value={id}>{name}{id === defaultProfile ? '（建議）' : ''}</option>)}
          </select>
        </label>
        {profile !== defaultProfile && <p>若要用{PROFILE_NAMES[profile]}模式轉譜，請在「轉譜設定」選擇此模式。</p>}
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
                <h2>選用模型</h2>
                <p>MuScriptor 可加入音符辨識。下載前請取得 Hugging Face 模型授權並在這台電腦設定讀取權杖。</p>
                {optional.map((model) => (
                  <div className="actions" key={model.id}>
                    <button className="btn" disabled={!!active || busy} onClick={() => void prepare([model])}>
                      <I.download />{model.cached ? `驗證 ${model.name}` : `下載 ${model.name}（${formatSize(model.download_bytes)}）`}
                    </button>
                    <span>{status(model)}</span>
                  </div>
                ))}
                <p className="note">
                  <a href="https://huggingface.co/MuScriptor/muscriptor-medium" target="_blank" rel="noreferrer">申請模型存取</a>
                  <a href="https://huggingface.co/docs/hub/security-tokens" target="_blank" rel="noreferrer">讀取權杖說明</a>
                </p>
              </>
            )}
          </>
        )}
      </details>
    </>
  );
}
