import { lazy, Suspense, useCallback, useEffect, useMemo, useState } from 'react';
import { api, Project } from '../shared/api';
import { ScoreConverter, useScoreImport } from '../scoreio/ScoreConverter';
import { StemsPage } from './Stems';
import { validateReference } from '../scoreio/reference';
import { PageLoading } from './Loading';
import { Notice } from '../shared/Dialog';
import { I } from '../shared/icons';
import { setAdvanced } from '../shared/show';
import { normalizeLang, setLang, t, useLang } from '../shared/i18n';

const ScorePage = lazy(() => import('../review/ScoreView').then(({ ScorePage }) => ({ default: ScorePage })));

type PanelState = {
  Page: '' | 'score' | 'stems' | 'convert';
  Project: string;
  Running: boolean;
  HasResult: boolean;
  Revision: number;
  ReviewSession: number;
  Sequence: number;
  Staged: string;
  StagedName: string;
  Theme?: 'dark' | 'light';
  Colors?: Record<string, string>;
  Advanced?: boolean;
  Lang?: string;
};

let lastColors = '';
let fadeTimer = 0;
// The shell's appearance and color scheme, which the embedded WebView does not get through
// prefers-color-scheme: the colors arrive as the CSS variables of shared/styles.css and fade in.
function applyAppearance(state: PanelState) {
  const root = document.documentElement;
  if (state.Theme) root.dataset.theme = state.Theme;
  const colors = JSON.stringify(state.Colors ?? {});
  if (!state.Colors || colors === lastColors) return;
  if (lastColors) {
    root.classList.add('theming');
    window.clearTimeout(fadeTimer);
    fadeTimer = window.setTimeout(() => root.classList.remove('theming'), 450);
  }
  lastColors = colors;
  for (const [name, value] of Object.entries(state.Colors)) root.style.setProperty(name, value);
}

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
  useLang();
  const [panel, setPanel] = useState<PanelState | null>(null);
  const [project, setProject] = useState<ReviewProject | null>(null);
  const [reviewed, setReviewed] = useState<ReviewProject[]>([]);
  const [drafts, setDrafts] = useState<ReadonlySet<string>>(() => new Set());
  const [errors, setError] = useState('');
  const [projectError, setProjectError] = useState('');
  const [overrides, setOverrides] = useState<Record<string, string> | null>(null);
  const [overrideBusy, setOverrideBusy] = useState(false);
  const [fetchAttempt, setFetchAttempt] = useState(0);
  const converter = useScoreImport();
  const [openedStage, setOpenedStage] = useState('');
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
      setError(t('app.desktopUnreachable'));
      return;
    }
    let mounted = true;
    const accept = (state: PanelState) => {
      applyAppearance(state);
      if (state.Advanced !== undefined) setAdvanced(state.Advanced);
      const lang = normalizeLang(state.Lang);
      if (lang) setLang(lang);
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
    // Only keeps the native song card in step; the upload itself already succeeded.
    else void bridgeAction('reference', target).catch(() => undefined);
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

  // A score picked with 開啟樂譜 in the shell: read it here and let the converter take it to the review.
  const staged = page === 'convert' ? panel?.Staged ?? '' : '';
  useEffect(() => {
    if (!staged || staged === openedStage) return;
    setOpenedStage(staged);
    const name = panel?.StagedName || 'score';
    void fetch(`/api/scores/staged/${encodeURIComponent(staged)}`, { cache: 'no-store' })
      .then((response) => {
        if (!response.ok) throw new Error(t('app.stagedReadFailed'));
        return response.blob();
      })
      .then((blob) => converter.open(new File([blob], name), true))
      .catch(report);
  }, [staged]);  // eslint-disable-line react-hooks/exhaustive-deps

  const fire = (action: string) => void bridgeAction(action, id).catch(report);
  const banner = (errors || projectError) && (projectError
    ? <Notice text={projectError} action={{ label: t('common.retry'), icon: <I.refresh size={16} />, run: () => setFetchAttempt((attempt) => attempt + 1) }} />
    : <Notice text={errors} onClose={() => setError('')} />);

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
            {page !== 'convert' && id && !current && !projectError && <PageLoading text={page === 'score' ? t('app.openingReview') : page === 'stems' ? t('app.loadingStems') : t('app.loadingProject')} />}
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
      <Suspense fallback={<PageLoading text={t('app.openingReview')} />}>
        <ScorePage project={entry.data} active={active} onUnsavedChange={setDraft}
          onAttachReference={(file) => onReference(file, id)} onClearReference={() => onReference(null, id)}
          onImportScore={onImportScore} />
      </Suspense>
    </main>
  );
}
