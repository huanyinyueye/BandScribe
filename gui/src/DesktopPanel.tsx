import { lazy, Suspense, useCallback, useEffect, useMemo, useState } from 'react';
import { api, Project } from './api';
import { Player } from './Player';
import { REFERENCE_FORMATS, ScoreConverter, useScoreImport } from './ScoreConverter';
import { StemsPage } from './Stems';
import { validateReference } from './reference';
import { PageLoading, ReviewSkeleton, StemsSkeleton } from './Loading';

const ScorePage = lazy(() => import('./ScoreView').then(({ ScorePage }) => ({ default: ScorePage })));

type PanelState = {
  Page: '' | 'score' | 'stems' | 'preview' | 'convert';
  Project: string;
  Running: boolean;
  HasResult: boolean;
  Revision: number;
  ReviewSession: number;
  Sequence: number;
};

type DesktopRuntime = {
  on: (name: string, listener: (state: PanelState) => void) => () => void;
  call: (method: string, ...args: string[]) => Promise<unknown>;
};

function desktopRuntime() {
  return (window as Window & { mygo?: DesktopRuntime }).mygo;
}

const bridgeAction = async (action: string, project: string) => {
  await desktopRuntime()!.call('BandScribePanel.Action', action, project);
};

type ReviewProject = { data: Project; key: string; reviewKey: string };

export function DesktopPanel() {
  const [panel, setPanel] = useState<PanelState | null>(null);
  const [project, setProject] = useState<ReviewProject | null>(null);
  const [reviewed, setReviewed] = useState<ReviewProject[]>([]);
  const [drafts, setDrafts] = useState<ReadonlySet<string>>(() => new Set());
  const [errors, setError] = useState('');
  const [projectError, setProjectError] = useState('');
  const [overrides, setOverrides] = useState<Record<string, string> | null>(null);
  const [overrideBusy, setOverrideBusy] = useState(false);
  const [referenceBusy, setReferenceBusy] = useState(false);
  const [fetchAttempt, setFetchAttempt] = useState(0);
  const converter = useScoreImport();
  const id = panel?.Project ?? '';
  const reviewKey = `${id}/${panel?.ReviewSession}`;
  const projectKey = `${reviewKey}/${panel?.Revision}`;
  const page = panel?.Page;
  const needsProject = Boolean(page && id && project?.key !== projectKey);

  const report = useCallback((error: unknown) =>
    setError(error instanceof Error ? error.message : String(error)), []);

  useEffect(() => {
    const runtime = desktopRuntime();
    if (!runtime) {
      setError('無法連接 BandScribe 桌面主程式。');
      return;
    }
    let mounted = true;
    const accept = (state: PanelState) => {
      if (mounted) setPanel((previous) => !previous || state.Sequence >= previous.Sequence ? state : previous);
    };
    const unsubscribe = runtime.on('bandscribe:panel', accept);
    void (runtime.call('BandScribePanel.Ready') as Promise<PanelState>).then(accept).catch((error) => {
      if (mounted) report(error);
    });
    return () => { mounted = false; unsubscribe(); };
  }, [report]);

  useEffect(() => {
    setOverrides(null);
    setError('');
  }, [reviewKey]);

  useEffect(() => {
    if (!needsProject) return;
    let mounted = true;
    setProjectError('');
    void api.project(id).then((result) => {
      if (mounted) setProject({ data: result, key: projectKey, reviewKey });
    }).catch((error) => {
      if (mounted) setProjectError(error instanceof Error ? error.message : String(error));
    });
    return () => { mounted = false; };
  }, [id, projectKey, reviewKey, needsProject, fetchAttempt]);

  const current = project?.reviewKey === reviewKey ? project.data : null;
  const showScore = Boolean(page === 'score' && current && panel?.HasResult);
  const rememberDraft = useCallback((key: string, dirty: boolean) => {
    setDrafts((previous) => {
      if (previous.has(key) === dirty) return previous;
      const updated = new Set(previous);
      if (dirty) updated.add(key);
      else updated.delete(key);
      return updated;
    });
  }, []);
  useEffect(() => {
    document.documentElement.toggleAttribute('data-review-draft', drafts.size > 0);
    document.documentElement.toggleAttribute('data-current-review-draft', drafts.has(reviewKey));
    document.documentElement.setAttribute('data-review-draft-projects',
      JSON.stringify([...drafts].map((key) => key.slice(0, key.lastIndexOf('/')))));
  }, [drafts, reviewKey]);

  const visibleReview = showScore ? project : null;
  const reviewPanels = useMemo(() => {
    const previous = reviewed.filter((entry, index) => {
      if (entry.data.meta.id === id) return entry.reviewKey === reviewKey && !visibleReview;
      return drafts.has(entry.reviewKey) || (index === 0 && !visibleReview);
    });
    return visibleReview ? [visibleReview, ...previous] : previous.map((entry) =>
      entry.reviewKey === project?.reviewKey ? project : entry);
  }, [reviewed, id, reviewKey, drafts, visibleReview, project]);
  useEffect(() => {
    if (reviewPanels.length !== reviewed.length || reviewPanels.some((entry, index) => entry !== reviewed[index])) {
      setReviewed(reviewPanels);
      for (const entry of reviewed) {
        if (entry.data.meta.id === id && entry.reviewKey !== reviewKey) rememberDraft(entry.reviewKey, false);
      }
    }
  }, [reviewPanels, reviewed, id, reviewKey, rememberDraft]);

  const updateReference = async (file: File | null, target: string, returnToScore = false) => {
    if (!target) return;
    if (file && !returnToScore) await validateReference(file);
    const reference = file ? await api.uploadReference(target, file) : (await api.clearReference(target), null);
    const withReference = (entry: ReviewProject) => entry.data.meta.id === target
      ? { ...entry, data: { ...entry.data, reference } } : entry;
    setProject((latest) => latest && withReference(latest));
    setReviewed((previous) => previous.map(withReference));
    if (returnToScore) await bridgeAction('review', target);
  };

  const previewReference = async (file: File | null) => {
    setReferenceBusy(true);
    setError('');
    try {
      await updateReference(file, id);
    } catch (error) {
      report(error);
    } finally {
      setReferenceBusy(false);
    }
  };

  const updateOverride = async (stem: string, state: string | null) => {
    setOverrideBusy(true);
    setError('');
    try {
      const result = await api.override(id, stem, state);
      setOverrides(result.stem_overrides);
    } catch (error) {
      report(error);
    } finally {
      setOverrideBusy(false);
    }
  };

  const fire = (action: string) => void bridgeAction(action, id).catch(report);
  const banner = (errors || projectError) && (
    <div className="app-err msg bad" role="alert">
      <span>{projectError || errors}</span>
      {projectError
        ? <button className="btn" onClick={() => setFetchAttempt((attempt) => attempt + 1)}>重試</button>
        : <button className="btn" onClick={() => setError('')}>關閉訊息</button>}
    </div>
  );

  return (
    <div className="app desktop-panel">
      {reviewPanels.map((entry) => {
        const active = showScore && entry.reviewKey === reviewKey;
        return <ReviewPanel key={entry.reviewKey} entry={entry} active={active} rememberDraft={rememberDraft}
          onReference={updateReference} onImportScore={() => fire('convert')}>{active && banner}</ReviewPanel>;
      })}
      {!showScore && (page || errors) && (
        <main className="doc">
          {banner}
          <div className="view">
            {page !== 'convert' && id && !current && !projectError && (page === 'score' ? <ReviewSkeleton />
              : page === 'stems' ? <StemsSkeleton /> : <PageLoading text="正在讀取專案" />)}
            {page === 'convert' && <ScoreConverter session={converter}
              onAttachReference={(file) => updateReference(file, id, true)}
              onOpenCreated={(newID) => bridgeAction('open', newID)}
              reviewProject={current && panel?.HasResult ? {
                name: current.meta.name, reference: current.reference?.filename ?? null,
              } : null} />}
            {page === 'stems' && current?.waveform && <StemsPage key={reviewKey} project={current}
              waveform={current.waveform} config={{ stem_overrides: overrides ?? current.config?.stem_overrides ?? {} }}
              running={overrideBusy || Boolean(panel?.Running)} overrideBusy={overrideBusy}
              onOverride={updateOverride} onRerun={() => fire('rerun')} />}
            {page === 'preview' && current?.waveform && <>
              <section className="sec">
                <h1>{current.meta.filename}</h1>
                <Player key={id} wave={current.waveform} src={api.fileUrl(id,
                  encodeURIComponent(current.meta.original ?? `input${current.meta.filename.match(/\.[^.]+$/)?.[0]?.toLowerCase() ?? ''}`))} />
              </section>
              <section className="sec">
                <h1>參考譜</h1>
                {current.reference && <div className="file-row">
                  <a className="file-name" href={api.fileUrl(id, current.reference.path.split('/').map(encodeURIComponent).join('/'))}
                    download={current.reference.filename} title="下載原檔">{current.reference.filename}</a>
                  <button className="btn" disabled={referenceBusy} onClick={() => void previewReference(null)}>移除</button>
                </div>}
                <label className={`btn ${referenceBusy ? 'disabled' : ''}`} aria-disabled={referenceBusy}>
                  {current.reference ? '更換參考譜' : '選擇 Guitar Pro 或 MusicXML 檔'}
                  <input type="file" hidden accept={REFERENCE_FORMATS.join(',')} disabled={referenceBusy} onChange={(event) => {
                    const file = event.target.files?.[0];
                    event.target.value = '';
                    if (file) void previewReference(file);
                  }} />
                </label>
                <p className="note">參考譜可在審譜頁對照及用合成音播放。</p>
              </section>
            </>}
          </div>
        </main>
      )}
    </div>
  );
}

function ReviewPanel({ entry, active, rememberDraft, onReference, onImportScore, children }: {
  entry: ReviewProject;
  active: boolean;
  rememberDraft: (key: string, dirty: boolean) => void;
  onReference: (file: File | null, id: string) => Promise<void>;
  onImportScore: () => void;
  children: React.ReactNode;
}) {
  const setDraft = useCallback((dirty: boolean) => rememberDraft(entry.reviewKey, dirty), [entry.reviewKey, rememberDraft]);
  const id = entry.data.meta.id;
  return (
    <main className="workspace" hidden={!active}>
      {children}
      <Suspense fallback={<ReviewSkeleton />}>
        <ScorePage project={entry.data} active={active} onUnsavedChange={setDraft}
          onAttachReference={(file) => onReference(file, id)} onClearReference={() => onReference(null, id)}
          onImportScore={onImportScore} />
      </Suspense>
    </main>
  );
}
