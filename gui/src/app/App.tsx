import { lazy, ReactNode, Suspense, useCallback, useEffect, useRef, useState } from 'react';
import { api, Config, Info, Job, Project, ProjectMeta, QuickAnalysis } from '../shared/api';
import { StemsPage } from './Stems';
import { REFERENCE_FORMATS, ScoreConverter, useScoreImport } from '../scoreio/ScoreConverter';
import { ModelSetup, profileName } from './ModelSetup';
import { WorkQueue } from './WorkQueue';
import { useWorkQueue } from './useWorkQueue';
import { familyIcon, I } from '../shared/icons';
import { familyLabel, fmtTime } from '../shared/display';
import { validateReference } from '../scoreio/reference';
import { Player } from '../shared/Player';
import { Hint } from '../shared/Hint';
import { WavyProgress } from '../shared/Loader';
import { askConfirm, Notice } from '../shared/Dialog';
import { PageLoading } from './Loading';
import { setAdvanced, useAdvanced } from '../shared/show';
import { LanguagePicker } from '../shared/LanguagePicker';
import { Key, t, tn, useLang } from '../shared/i18n';
import { ConsentDialog } from '../export/ContributionConsent';
import { ContributionSettings } from '../export/ContributionSettings';
import { ShareConsentDialog, SharedSettings } from '../review/SharedConsent';

const ScorePage = lazy(() => import('../review/ScoreView').then(({ ScorePage }) => ({ default: ScorePage })));

type Page = 'import' | 'queue' | 'settings' | 'progress' | 'stems' | 'score' | 'export' | 'convert' | 'models' | 'about';
const hasScoreResult = (project: Project | null) => project?.meta.kind === 'score'
  ? Boolean(project.score && project.exports.length) : project?.manifest?.status === 'done';
// Labels are dictionary keys, looked up at render time so a language switch shows at once.
const PAGES: { id: Page; label: Key; icon: () => ReactNode; needsProject?: boolean; needsResult?: boolean }[] = [
  { id: 'import', label: 'app.pageImport', icon: () => <I.upload /> },
  { id: 'queue', label: 'app.pageQueue', icon: () => <I.queue /> },
  { id: 'convert', label: 'app.pageConvert', icon: () => <I.file /> },
  { id: 'settings', label: 'app.pageSettings', icon: () => <I.sliders />, needsProject: true },
  { id: 'progress', label: 'app.pageProgress', icon: () => <I.cpu />, needsProject: true },
  { id: 'score', label: 'app.pageScore', icon: () => <I.score />, needsResult: true },
  { id: 'stems', label: 'app.pageStems', icon: () => <I.stems />, needsResult: true },
  { id: 'export', label: 'common.export', icon: () => <I.download />, needsResult: true },
];
const STAGE_KEYS: Record<string, Key> = {
  load: 'app.stageLoad', beats: 'app.stageBeats', separate: 'app.stageSeparate', attribute: 'app.stageAttribute',
  transcribe: 'app.stageTranscribe', tab: 'app.stageTab', notation: 'app.stageNotation', qa: 'app.stageQa', export: 'common.export',
};
const stageLabel = (stage: string) => (STAGE_KEYS[stage] ? t(STAGE_KEYS[stage]) : stage);

const REF_ACCEPT = REFERENCE_FORMATS.join(',');
const FORMAT_NAMES: Record<string, string> = { gp: 'Guitar Pro 8', gp5: 'Guitar Pro 5', mid: 'MIDI', musicxml: 'MusicXML' };
const errText = (e: any) => String(e?.message ?? e);

export function App() {
  useLang();
  const [page, setPage] = useState<Page>('import');
  const queue = useWorkQueue();
  const scoreImport = useScoreImport();
  const [info, setInfo] = useState<Info | null>(null);
  const [project, setProject] = useState<Project | null>(null);
  const [config, setConfig] = useState<Config | null>(null);
  const [job, setJob] = useState<Job | null>(null);
  const [reviewedId, setReviewedId] = useState<string | null>(null);
  const [starting, setStarting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const selectedProject = useRef<string | null>(null);
  const selection = useRef(0);
  const reviewDraft = useRef(false);
  const [unsaved, setUnsaved] = useState(false);
  const projectId = project?.meta.id ?? null;

  useEffect(() => { api.info().then(setInfo).catch((e) => setError(errText(e))); }, []);

  const refresh = useCallback(async (id: string) => {
    const p = await api.project(id);
    if (selectedProject.current === id) setProject(p);
  }, []);

  const openProject = useCallback(async (id: string, review = false) => {
    setError(null);
    const request = ++selection.current;
    const p = await api.project(id);
    if (request !== selection.current) return;
    if (selectedProject.current !== id && reviewDraft.current &&
        !await askConfirm({ title: t('app.discardTitle'), body: t('app.discardBody'), confirm: t('app.discardConfirm'), danger: true })) return;
    selectedProject.current = id;
    setProject(p);
    setJob(p.job ?? null);
    if ((review || p.meta.kind === 'score') && hasScoreResult(p)) setPage('score');
  }, []);

  const setReviewDraft = useCallback((dirty: boolean) => {
    reviewDraft.current = dirty;
    setUnsaved(dirty);
    document.documentElement.toggleAttribute('data-review-draft', dirty);
  }, []);

  // Config: the profile defaults, overlaid with what this project last used.
  useEffect(() => {
    if (!info || !project) return;
    const profile = project.config?.profile ?? info.default_profile;
    setConfig({ ...info.defaults[profile], ...(project.config ?? {}) } as Config);
  }, [info, project?.meta.id]);  // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (page === 'score' && projectId) setReviewedId(projectId);
  }, [page, projectId]);

  // Follow the active job.
  useEffect(() => {
    if (!job || ['done', 'failed', 'cancelled'].includes(job.status)) return;
    return api.watchJob(job.id, (j) => {
      if (selectedProject.current !== j.project) return;
      setJob(j);
      if (['done', 'failed', 'cancelled'].includes(j.status)) {
        void refresh(j.project).catch((failure) => setError(errText(failure)));
      }
    });
  }, [job?.id]);  // eslint-disable-line react-hooks/exhaustive-deps

  const start = async (cfg: Config) => {
    if (!projectId || starting) return;
    if (reviewDraft.current && !await askConfirm({ title: t('app.rerunTitle'), body: t('app.rerunBody'), confirm: t('app.rerunConfirm'), danger: true })) return;
    setError(null);
    setStarting(true);
    try {
      const { profile, separator_primary, separator_secondary, pitched_transcribers, drum_transcribers,
        mix_vote, low_confidence, strict, guitar_tuning, bass_tuning, instruments, exports, title,
        max_span, stem_overrides } = cfg;
      const j = await api.run(projectId, { profile, separator_primary, separator_secondary,
        pitched_transcribers, drum_transcribers, mix_vote, low_confidence, strict, guitar_tuning,
        bass_tuning, instruments, exports, title, max_span, stem_overrides });
      if (selectedProject.current === projectId) {
        setJob(j);
        setPage('progress');
      }
    } catch (e) {
      setError(errText(e));
    } finally {
      setStarting(false);
    }
  };

  const attachReference = async (file: File) => {
    if (!projectId) return;
    await validateReference(file);
    await api.uploadReference(projectId, file);
    await refresh(projectId);
  };
  const clearReference = async () => {
    if (!projectId) return;
    await api.clearReference(projectId);
    await refresh(projectId);
  };

  const hasResult = hasScoreResult(project);
  const scoreOnly = project?.meta.kind === 'score';
  const running = starting || (!!job && ['queued', 'running'].includes(job.status));
  const showScore = page === 'score' && project && hasResult;

  const attachImportedScore = async (file: File) => {
    if (!projectId || !hasResult) return;
    const reference = await api.uploadReference(projectId, file);
    setProject((current) => current?.meta.id === projectId ? { ...current, reference } : current);
    setPage((current) => current === 'convert' && selectedProject.current === projectId ? 'score' : current);
  };

  // Icon tabs: the name shows as a tooltip and to screen readers.
  const tab = (id: Page, icon: ReactNode, label: string, disabled = false) => (
    <button key={id} className={`tab icon ${page === id ? 'on' : ''}`} aria-current={page === id ? 'page' : undefined}
      disabled={disabled} onClick={() => setPage(id)} aria-label={label} title={label}>
      {icon}
      {id === 'queue' && queue.pendingCount > 0 && <span className="tab-pct">{queue.pendingCount}</span>}
      {id === 'convert' && scoreImport.recognizing && <span className="tab-dot busy" title={t('app.recognizing')} />}
      {id === 'convert' && !scoreImport.recognizing && scoreImport.recognized && <span className="tab-dot" title={t('app.recognized')} />}
      {id === 'progress' && running && <span className="tab-pct">{Math.round((job?.overall ?? 0) * 100)}%</span>}
    </button>
  );

  const banner = error && <Notice text={error} onClose={() => setError(null)} />;

  return (
    <div className="app">
      <ConsentDialog />
      <ShareConsentDialog />
      <header className="topbar">
        <button className="brand" onClick={() => setPage('import')} title={t('app.homeTip', { version: info?.version ?? '' })}>
          <img src="/logo.png" alt="" width={28} height={28} />BandScribe
        </button>
        {project ? (
          <button className="song" title={hasResult ? t('app.songOpenReview', { name: project.meta.filename }) : project.meta.filename}
            disabled={!hasResult} onClick={() => setPage('score')}>
            <I.song size={14} /><span className="song-name">{project.meta.name}</span>
            {running && <span className="song-state">{Math.round((job?.overall ?? 0) * 100)}%</span>}
            {!running && unsaved && <span className="song-state draft" title={t('app.unsavedReview')}>●</span>}
          </button>
        ) : null}
        <nav className="tabs" aria-label={t('app.navPages')}>
          {PAGES.filter((p) => !scoreOnly || !['settings', 'progress', 'stems', 'export'].includes(p.id))
            .map((p) => tab(p.id, p.icon(), t(p.label), (p.needsProject && !project) || (p.needsResult && !hasResult)))}
        </nav>
        <span className="spacer" />
        <nav className="tabs aux" aria-label={t('app.navOther')}>
          {tab('models', <I.cpu />, t('app.models'))}
          {tab('about', <I.info />, t('app.aboutVersion', { version: info?.version ?? '' }))}
        </nav>
      </header>
      {project && hasResult && (showScore || reviewedId === projectId) && (
        <main className="workspace" style={showScore ? undefined : { display: 'none' }}>
          {showScore && banner}
          <Suspense fallback={<PageLoading text={t('app.openingReview')} />}>
            <ScorePage key={projectId} project={project} active={Boolean(showScore)}
              onUnsavedChange={setReviewDraft} onAttachReference={attachReference} onClearReference={clearReference}
              onImportScore={() => setPage('convert')} />
          </Suspense>
        </main>
      )}
      {!showScore && (
        <main className="doc">
          {banner}
          <div className="view">
            {page === 'import' && (
              <ImportPage project={project} onOpen={openProject} onError={setError} busy={running}
                onAttachReference={attachReference} onClearReference={clearReference}
                onNext={() => setPage('settings')} onReview={() => setPage('score')}
                onModels={() => setPage('models')} onConvert={() => setPage('convert')}
                onBatch={() => setPage('queue')} completedBatch={queue.items.length - queue.pendingCount}
                mode={config?.profile ? profileName(config.profile) : undefined}
                onStart={config ? () => void start(config) : undefined} />
            )}
            {page === 'queue' && <WorkQueue queue={queue} onOpenProject={(id) => openProject(id, true)} />}
            {page === 'settings' && info && config && (
              <SettingsPage info={info} config={config} setConfig={setConfig} running={running}
                onStart={() => start(config)} />
            )}
            {page === 'progress' && (
              <ProgressPage job={job} project={project} onCancel={async () => {
                if (!job) return;
                try {
                  const cancelled = await api.cancel(job.id);
                  if (selectedProject.current === cancelled.project) setJob(cancelled);
                } catch (failure) { setError(errText(failure)); }
              }}
                onView={() => setPage('score')} />
            )}
            {page === 'stems' && project?.waveform && config && (
              <StemsPage project={project} waveform={project.waveform} config={config} running={running}
                onOverride={async (stem, state) => {
                  const r = await api.override(project.meta.id, stem, state);
                  setConfig({ ...config, stem_overrides: r.stem_overrides });
                }}
                onRerun={() => start(config)} />
            )}
            {page === 'export' && project && <ExportPage project={project} onError={setError} />}
            {page === 'models' && info && <ModelSetup busy={running || queue.pendingCount > 0}
              defaultProfile={info.default_profile} onImport={() => setPage('import')} />}
            {page === 'convert' && <ScoreConverter session={scoreImport} onAttachReference={attachImportedScore}
              onOpenCreated={(id) => openProject(id, true)}
              reviewProject={project && hasResult ? { name: project.meta.name, reference: project.reference?.filename ?? null } : null} />}
            {page === 'about' && info && <AboutPage info={info} />}
          </div>
        </main>
      )}
    </div>
  );
}

function Fact({ k, v, sub }: { k: string; v: ReactNode; sub?: string }) {
  return (
    <div className="fact">
      <span className="fact-k">{k}</span>
      <span className="fact-v">{v}</span>
      {sub && <span className="fact-s">{sub}</span>}
    </div>
  );
}

const recentProjectPageSize = 10;

function ImportPage({ project, onOpen, onError, onNext, onReview, busy, onAttachReference, onClearReference,
  onModels, onConvert, onBatch, completedBatch, mode, onStart }: {
  project: Project | null; onOpen: (id: string, review?: boolean) => Promise<void>; onError: (e: string | null) => void;
  onNext: () => void; onReview: () => void; busy: boolean;
  onAttachReference: (f: File) => Promise<void>; onClearReference: () => Promise<void>;
  onModels: () => void; onConvert: () => void; onBatch: () => void;
  completedBatch: number; mode?: string; onStart?: () => void;
}) {
  const [over, setOver] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [quick, setQuick] = useState<QuickAnalysis | null>(null);
  const [analyzing, setAnalyzing] = useState(false);
  const [recent, setRecent] = useState<ProjectMeta[] | null>(null);
  const [recentLimit, setRecentLimit] = useState(recentProjectPageSize);
  const [refBusy, setRefBusy] = useState<'up' | 'rm' | null>(null);
  const [refError, setRefError] = useState<string | null>(null);
  const input = useRef<HTMLInputElement>(null);
  const refInput = useRef<HTMLInputElement>(null);

  useEffect(() => {
    let current = true;
    api.projects().then((projects) => { if (current) setRecent(projects); }).catch(() => {
      if (current) setRecent([]);
    });
    return () => { current = false; };
  }, [project?.meta.id, project?.manifest?.status, completedBatch]);
  useEffect(() => { setQuick(null); setRefError(null); }, [project?.meta.id]);

  const send = async (file: File | undefined) => {
    if (!file) return;
    onError(null);
    setUploading(true);
    try {
      const meta = await api.upload(file);
      await onOpen(meta.id);
    } catch (e) {
      onError(t('app.importFailed', { error: errText(e) }));
    } finally {
      setUploading(false);
      if (input.current) input.current.value = '';
    }
  };
  const analyze = async () => {
    if (!project) return;
    setAnalyzing(true);
    try { setQuick(await api.analyze(project.meta.id)); } catch (e) { onError(errText(e)); }
    setAnalyzing(false);
  };
  const attach = async (file: File | undefined) => {
    if (!file) return;
    setRefBusy('up');
    setRefError(null);
    try { await onAttachReference(file); } catch (e) { setRefError(t('app.uploadFailed', { error: errText(e) })); }
    finally { setRefBusy(null); if (refInput.current) refInput.current.value = ''; }
  };
  const detach = async () => {
    setRefBusy('rm');
    setRefError(null);
    try { await onClearReference(); } catch (e) { setRefError(t('app.removeFailed', { error: errText(e) })); }
    finally { setRefBusy(null); }
  };

  const a = project?.analysis;
  const done = project?.manifest?.status === 'done';
  const ref = project?.reference ?? null;
  const ext = project ? project.meta.filename.slice(project.meta.filename.lastIndexOf('.')).toLowerCase() : '';

  const drop = (
    <div className={`drop ${over ? 'over' : ''} ${project ? 'compact' : ''}`} role="button" tabIndex={0}
      aria-busy={uploading}
      onClick={() => !uploading && input.current?.click()}
      onKeyDown={(e) => (e.key === 'Enter' || e.key === ' ') && !uploading && input.current?.click()}
      onDragOver={(e) => { e.preventDefault(); setOver(true); }}
      onDragLeave={() => setOver(false)}
      onDrop={(e) => { e.preventDefault(); setOver(false); void send(e.dataTransfer.files[0]); }}>
      <I.upload size={project ? 16 : 28} />
      <span className="drop-main">{uploading ? t('app.importing') : project ? t('app.importAnother') : t('app.dropHint')}</span>
      <span className="drop-sub">MP3 · WAV · FLAC</span>
      <input ref={input} type="file" accept=".mp3,.wav,.flac" hidden onChange={(e) => void send(e.target.files?.[0])} />
    </div>
  );

  return (
    <>
      <div className="view-h">
        <h1>{t('app.pageImport')}</h1>
        <Hint text={t('app.importTip')} />
        <div className="icon-actions">
          {project && drop}
          <button className="tbtn" onClick={onBatch} aria-label={t('app.batchAdd')} title={t('app.batchAdd')}><I.queue /></button>
          <button className="tbtn" onClick={onConvert} aria-label={t('app.openScoreLabel')} title={t('app.openScoreTip')}><I.file /></button>
          <button className="tbtn" onClick={onModels} aria-label={t('app.models')} title={t('app.models')}><I.cpu /></button>
        </div>
      </div>
      {!project && drop}

      {project?.meta.kind === 'score' && (
        <div className="actions">
          <button className="btn primary" onClick={onReview}><I.score />{t('app.continueReview')}</button>
          <span className="muted">{t('app.importedScoreName', { name: project.meta.name })}</span>
        </div>
      )}
      {project?.waveform && (
        <>
          <section className="sec">
            <div className="sec-h">
              <I.song /><span className="sec-t" title={project.meta.filename}>{project.meta.filename}</span>
              <span className="spacer" />
              <span className="dim mono">{project.waveform.orig_sr} Hz · {project.waveform.orig_channels === 1 ? t('app.mono') : t('app.channels', { n: project.waveform.orig_channels })}</span>
            </div>
            <Player src={api.fileUrl(project.meta.id, `input${ext}`)} wave={project.waveform} />
            <div className="facts">
              <Fact k={t('app.factLength')} v={fmtTime(project.waveform.duration)} />
              {a ? (
                <>
                  <Fact k={t('app.factTempo')} v={a.global_bpm} sub="BPM" />
                  <Fact k={t('app.factTimeSig')} v={`${a.meter.dominant[0]}/${a.meter.dominant[1]}`}
                    sub={a.meter.changes.length > 1 ? t('app.meterChanges', { count: a.meter.changes.length - 1 }) : t('app.noMeterChange')} />
                  <Fact k={t('app.factKey')} v={a.key?.name ?? '–'} sub={t('app.keyFromNotes')} />
                  <Fact k={t('app.factBars')} v={a.bars.length} />
                </>
              ) : quick ? (
                <>
                  <Fact k={t('app.factTempo')} v={quick.bpm} sub={quick.tempo_changes ? t('app.tempoChanges', { count: quick.tempo_changes }) : t('app.tempoSteady')} />
                  <Fact k={t('app.factTimeSig')} v={`${quick.meter[0]}/${quick.meter[1]}`} sub={quick.meter_changes ? t('app.meterChanges', { count: quick.meter_changes }) : t('app.noMeterChange')} />
                  <Fact k={t('app.factKey')} v={quick.key_guess} sub={t('app.keyRough')} />
                </>
              ) : (
                <div className="fact act">
                  <button className="tbtn" disabled={analyzing || busy} onClick={analyze}
                    aria-label={t('app.analyzeTip')} title={analyzing ? t('app.analyzing') : t('app.analyzeTip')}>
                    <I.target />
                  </button>
                </div>
              )}
            </div>
          </section>

          <div className="actions">
            {done && <button className="btn primary" onClick={onReview}><I.score />{t('app.startReview')}</button>}
            {!done && <button className="btn primary" disabled={!onStart || busy} onClick={onStart}>
              <I.play />{t('app.startTranscribe')}
            </button>}
            <button className="tbtn" onClick={onNext} aria-label={done ? t('app.retuneTip') : t('app.pageSettings')}
              title={done ? t('app.retuneTip') : mode ? t('app.settingsMode', { mode }) : t('app.pageSettings')}><I.sliders /></button>
          </div>

          <section className="sec">
            <div className="file-row">
              <span title={t('app.referenceOptional')}><I.book /></span>
              {ref ? <a className="file-name" href={api.fileUrl(project.meta.id, ref.path.split('/').map(encodeURIComponent).join('/'))}
                download={ref.filename} title={t('app.downloadOriginal')}>{ref.filename}</a>
                : <span className="dim">{t('app.reference')}</span>}
              <Hint text={t('app.referenceTip')} />
              <span className="spacer" />
              <button className="tbtn" disabled={!!refBusy} onClick={() => refInput.current?.click()}
                aria-label={ref ? t('app.replaceReference') : t('app.attachReference')} title={refBusy === 'up' ? t('app.uploading') : ref ? t('app.replaceReference') : t('app.attachReference')}>
                {ref ? <I.refresh /> : <I.plus />}
              </button>
              {ref && <button className="tbtn" disabled={!!refBusy} onClick={detach}
                aria-label={t('app.removeReference')} title={refBusy === 'rm' ? t('app.removing') : t('app.removeReference')}><I.trash /></button>}
            </div>
            <input ref={refInput} type="file" accept={REF_ACCEPT} hidden onChange={(e) => void attach(e.target.files?.[0])} />
            {refError && <div className="msg bad" role="alert"><I.error />{refError}</div>}
          </section>
        </>
      )}

      <Hint icon={<I.lock size={14} />} text={t('app.rightsNote')} />

      <section className="sec plain">
        <div className="sec-h"><span className="sec-t">{t('app.recentProjects')}</span></div>
        {recent === null ? <div className="dim">{t('app.reading')}</div>
          : recent.length === 0 ? <div className="dim">{t('app.noProjects')}</div> : (
            <>
              <ul className="list" id="recent-projects">
                {recent.slice(0, recentLimit).map((r) => (
                  <li key={r.id} className={r.id === project?.meta.id ? 'cur' : ''}>
                    <button className="list-row" onClick={() => void onOpen(r.id, true).catch((e) => onError(errText(e)))}>
                      <I.song />
                      <span className="list-name">{r.name}</span>
                      <span className="list-meta" title={r.status === 'done' ? (r.kind === 'score' ? t('app.importedScore') : t('app.statusTranscribed'))
                        : r.status === 'new' ? t('app.statusNew') : r.status}>
                        {r.status === 'done' ? <I.ok size={14} className="good" /> : r.status === 'new' ? <span className="st-dot" />
                          : r.status === 'failed' ? <I.warn size={14} className="warn" /> : <I.refresh size={14} />}
                      </span>
                      <span className="list-go" title={r.status === 'done' ? t('app.pageScore') : t('common.open')}><I.right size={14} /></span>
                    </button>
                  </li>
                ))}
              </ul>
              {recent.length > recentLimit && (
                <button className="btn" type="button" aria-controls="recent-projects"
                  onClick={() => setRecentLimit((limit) => limit + recentProjectPageSize)}>
                  {t('app.moreProjects', { n: recent.length - recentLimit })}
                </button>
              )}
            </>
          )}
      </section>
    </>
  );
}

function SettingsPage({ info, config, setConfig, running, onStart }: {
  info: Info; config: Config; setConfig: (c: Config) => void; running: boolean; onStart: () => void;
}) {
  const set = <K extends keyof Config>(k: K, v: Config[K]) => setConfig({ ...config, [k]: v });
  const seps = info.models.filter((m) => m.task === 'separation');
  const model = (id: string) => info.models.find((m) => m.id === id);
  const label = (id: string) => {
    const m = model(id);
    return m ? (m.status === 'disabled' ? t('app.experimental', { name: m.name }) : m.name) : id;
  };
  const toggle = (list: string[], v: string) => (list.includes(v) ? list.filter((x) => x !== v) : [...list, v]);
  // Order matters: the first engine is the primary, the second the cross-check.
  const pitchedChoices: { key: string; list: string[]; text: string }[] = [
    { key: 'both', list: ['muscriptor_medium', 'basic_pitch'],
      text: t('app.pitchedBoth', { a: label('muscriptor_medium'), b: label('basic_pitch') }) },
    { key: 'muscriptor', list: ['muscriptor_medium'], text: t('app.pitchedOnly', { name: label('muscriptor_medium') }) },
    { key: 'basic_pitch', list: ['basic_pitch'], text: t('app.pitchedOnly', { name: label('basic_pitch') }) },
  ];
  const pitchedKey = pitchedChoices.find((c) => c.list.join() === config.pitched_transcribers.join())?.key ?? 'custom';
  const drumChoices = ['muscriptor_medium', 'adtof'];
  const advanced = useAdvanced();
  const usesMus = [...config.pitched_transcribers, ...config.drum_transcribers, config.mix_vote ?? '']
    .some((id) => id.startsWith('muscriptor_'));
  return (
    <>
      <div className="view-h"><h1>{t('common.settings')}</h1></div>
      <section className="sec">
        <div className="form">
          <label className="field"><span>{t('app.profile')}</span>
            <select value={config.profile} onChange={(e) => setConfig({ ...config, ...info.defaults[e.target.value],
              title: config.title, stem_overrides: config.stem_overrides })}>
              <option value="lightweight">{t('app.profileLightweightOption')}</option>
              <option value="balanced">{t('app.profileBalancedOption')}</option>
              <option value="quality">{t('app.profileQualityOption')}</option>
            </select>
          </label>
          <label className="field"><span>{t('app.title')}</span>
            <input type="text" value={config.title ?? ''} placeholder={t('app.titlePlaceholder')}
              onChange={(e) => set('title', e.target.value || null)} />
          </label>
        </div>
      </section>

      {advanced && <details className="sec">
        <summary className="sec-h"><I.cpu /><span className="sec-t">{t('app.advancedModels')}</span></summary>
        <div className="form">
          <label className="field"><span>{t('app.primarySeparator')}</span>
            <select value={config.separator_primary} onChange={(e) => set('separator_primary', e.target.value)}>
              {seps.map((m) => <option key={m.id} value={m.id}>{label(m.id)}</option>)}
            </select>
            <small>{t('app.primarySeparatorHint')}</small>
          </label>
          <label className="field"><span>{t('app.secondarySeparator')}</span>
            <select value={config.separator_secondary ?? ''} onChange={(e) => set('separator_secondary', e.target.value || null)}>
              <option value="">{t('app.none')}</option>
              {seps.filter((m) => m.id !== config.separator_primary && m.id !== 'mvsep_mega53')
                .map((m) => <option key={m.id} value={m.id}>{label(m.id)}</option>)}
            </select>
            <small>{t('app.secondarySeparatorHint')}</small>
          </label>
          <label className="field span2"><span>{t('app.pitchedEngine')}</span>
            <select value={pitchedKey}
              onChange={(e) => set('pitched_transcribers', pitchedChoices.find((c) => c.key === e.target.value)!.list)}>
              {pitchedChoices.map((c) => <option key={c.key} value={c.key}>{c.text}</option>)}
              {pitchedKey === 'custom' && (
                <option value="custom" disabled>{t('app.currentSetting', { value: config.pitched_transcribers.map(label).join(' → ') })}</option>
              )}
            </select>
            <small>{t('app.pitchedHint')}</small>
          </label>
          <div className="field"><span>{t('app.drumEngine')}</span>
            <div className="checks">
              {drumChoices.map((id) => {
                const on = config.drum_transcribers.includes(id);
                return (
                  <label key={id} className="check">
                    <input type="checkbox" checked={on} disabled={on && config.drum_transcribers.length === 1}
                      onChange={() => set('drum_transcribers', toggle(config.drum_transcribers, id))} />
                    {label(id)}
                  </label>
                );
              })}
            </div>
          </div>
          <div className="field"><span>{t('app.stageAttribute')}</span>
            <label className="check">
              <input type="checkbox" checked={!!config.mix_vote}
                onChange={(e) => set('mix_vote', e.target.checked ? 'muscriptor_medium' : null)} />
              {t('app.mixVote', { name: label(config.mix_vote ?? 'muscriptor_medium') })}
            </label>
          </div>
        </div>
        <div className="sec-h"><I.warn /><span className="sec-t">{t('app.lowConfidence')}</span></div>
        <div className="form">
          <label className="field"><span>{t('app.threshold')} <b className="mono">{config.low_confidence.toFixed(2)}</b></span>
            <input type="range" min={0} max={1} step={0.05} value={config.low_confidence}
              onChange={(e) => set('low_confidence', Number(e.target.value))} />
            <small>{t('app.thresholdHint')}</small>
          </label>
          <div className="field"><span>{t('app.strictLabel')}</span>
            <label className="check">
              <input type="checkbox" checked={config.strict} onChange={(e) => set('strict', e.target.checked)} />
              {t('app.strictRemove')}
            </label>
          </div>
        </div>
        {usesMus && <Hint icon={<I.lock size={14} />} text={t('app.muscriptorGated')} />}
      </details>}

      <section className="sec">
        <div className="sec-h"><I.guitar /><span className="sec-t">{t('app.instrumentsTuning')}</span></div>
        <div className="inst">
          {info.defaults.quality.instruments.map((f) => {
            const on = config.instruments.includes(f);
            return (
              <button key={f} className={`inst-b ${on ? 'on' : ''}`} aria-pressed={on}
                onClick={() => set('instruments', toggle(config.instruments, f))}>
                {familyIcon(f, { size: 18 })}<span>{familyLabel(f)}</span>
              </button>
            );
          })}
        </div>
        <div className="form">
          {(['guitar', 'bass'] as const).map((inst) => (
            <label key={inst} className="field"><span>{t('app.tuningFor', { name: familyLabel(inst) })}</span>
              <select value={inst === 'guitar' ? config.guitar_tuning : config.bass_tuning}
                onChange={(e) => set(inst === 'guitar' ? 'guitar_tuning' : 'bass_tuning', e.target.value)}>
                <option value="auto">{t('app.tuningAuto')}</option>
                {info.tunings.filter((tuning) => tuning.instrument === inst).map((tuning) => <option key={tuning.key} value={tuning.key}>{tuning.name}</option>)}
              </select>
            </label>
          ))}
        </div>
      </section>


      <div className="actions">
        <button className="btn primary" disabled={running || config.instruments.length === 0} onClick={onStart}>
          <I.play />{running ? t('app.processing') : t('app.startTranscribe')}
        </button>
        {config.instruments.length === 0 && <span className="dim">{t('app.pickInstrument')}</span>}
      </div>
    </>
  );
}

function ProgressPage({ job, project, onCancel, onView }: {
  job: Job | null; project: Project | null; onCancel: () => void; onView: () => void;
}) {
  const manifest = project?.manifest;
  const advanced = useAdvanced();
  if (!job && !manifest) {
    return (<><div className="view-h"><h1>{t('app.progressTitle')}</h1></div><p className="dim">{t('app.notStarted')}</p></>);
  }
  const stages = job?.stages ?? Object.keys(STAGE_KEYS);
  const idx = job ? stages.indexOf(job.stage) : stages.length;
  const status = job?.status ?? manifest?.status;
  const statusText: Record<string, string> = {
    queued: t('app.statusQueued'), running: t('app.statusRunning'), done: t('common.done'), failed: t('app.statusFailed'), cancelled: t('app.statusCancelled'),
  };
  const statusIcon = status === 'done' ? <I.ok className="good" /> : status === 'failed' ? <I.error className="bad" />
    : status === 'cancelled' ? <I.stop /> : <I.refresh />;
  return (
    <>
      <div className="view-h"><h1>{t('app.progressTitle')}</h1></div>
      <section className="sec">
        <div className="sec-h">
          {statusIcon}<span className="sec-t">{statusText[status] ?? status}</span>
          <span className="spacer" />
          {job && (
            <span className="dim mono">
              {fmtTime(job.elapsed)}{job.eta != null && job.status === 'running' ? ` · ${t('app.remaining', { time: fmtTime(job.eta) })}` : ''} · VRAM {job.vram_gb.toFixed(2)} GB
            </span>
          )}
        </div>
        {job && (
          <>
            <WavyProgress value={job.overall} label={t('app.transcribeProgress')} />
            <div className="dim job-msg" aria-live="polite">{job.message}</div>
            <ol className="stages">
              {stages.map((s, i) => {
                const done = job.status === 'done' || i < idx;
                const cur = i === idx && job.status === 'running';
                const frac = done ? 1 : i === idx ? job.stage_fraction : 0;
                return (
                  <li key={s} className={done ? 'done' : cur ? 'cur' : ''}>
                    <span className="st-i">{done ? <I.check size={14} /> : <span className="st-dot" />}</span>
                    <span className="st-n">{stageLabel(s)}</span>
                    <WavyProgress value={frac} label={t('app.stageProgress', { stage: stageLabel(s) })} />
                    <span className="st-p mono">{Math.round(frac * 100)}%</span>
                  </li>
                );
              })}
            </ol>
          </>
        )}
        {job?.error && <div className="msg bad pre"><I.error />{job.error}</div>}
        <div className="actions">
          {job && ['queued', 'running'].includes(job.status) && <button className="btn danger" onClick={onCancel}><I.stop />{t('common.cancel')}</button>}
          {status === 'done' && <button className="btn primary" onClick={onView}><I.score />{t('app.startReview')}</button>}
        </div>
      </section>
      {advanced && manifest && (
        <section className="sec">
          <div className="sec-h"><I.cpu /><span className="sec-t">{t('app.lastRun')}</span></div>
          {manifest.warnings?.length > 0 && (
            <ul className="warns">{manifest.warnings.map((w: string, i: number) => <li key={i}><I.warn size={14} />{w}</li>)}</ul>
          )}
          <table className="tbl">
            <thead><tr><th>{t('app.colModel')}</th><th>{t('app.colDevice')}</th><th className="r">{t('app.colPeakVram')}</th><th className="r">{t('app.colTime')}</th><th className="r">{t('app.colOomRetries')}</th></tr></thead>
            <tbody>
              {Object.entries(manifest.separation ?? {}).filter(([k]) => k !== 'cached').map(([id, s]: [string, any]) => (
                <tr key={id}><td>{id}</td><td>{s.device}</td><td className="r mono">{s.peak_vram_gb} GB</td>
                  <td className="r mono">{s.seconds} s</td><td className="r mono">{s.oom_retries}</td></tr>
              ))}
              {Object.entries(manifest.transcription ?? {}).map(([id, run]: [string, any]) => (
                <tr key={id}><td>{id}</td><td>{run.last_run?.device ?? '–'}</td>
                  <td className="r mono">{run.last_run ? `${run.last_run.peak_vram_gb} GB` : '–'}</td><td className="r mono">{run.seconds} s</td>
                  <td className="r mono">{run.last_run?.oom_retries ?? '–'}</td></tr>
              ))}
            </tbody>
          </table>
          {manifest.separation?.cached && <p className="note"><I.info size={14} />{t('app.separationCached')}</p>}
        </section>
      )}
    </>
  );
}

function ExportPage({ project, onError }: { project: Project; onError: (e: string | null) => void }) {
  const advanced = useAdvanced();
  const order = ['gp', 'gp5', 'mid', 'musicxml'];
  const files = [...project.exports].sort((a, b) => order.indexOf(a.split('.').pop()!) - order.indexOf(b.split('.').pop()!));
  const [format, setFormat] = useState(files[0] ?? '');
  const gp = project.manifest?.exports?.gp;
  const pid = project.meta.id;
  const fileUrl = (file: string) => api.fileUrl(pid, `run/exports/${encodeURIComponent(file)}`);
  const record = (icon: ReactNode, name: string, file: string) => (
    <li key={file}>
      <span className="ex-i">{icon}</span>
      <span className="ex-n">{name}</span>
      <span className="ex-f mono">{file}</span>
      <a className="tbtn" href={api.fileUrl(pid, `run/${file}`)} download={file} aria-label={t('app.downloadFile', { file })} title={t('app.downloadFile', { file })}><I.download /></a>
    </li>
  );
  return (
    <>
      <div className="view-h">
        <h1>{t('common.export')}</h1>
        <Hint text={t('app.exportTip')} />
        <button className="tbtn" onClick={() => api.openFolder(pid).catch((e) => onError(errText(e)))}
          aria-label={t('app.openOutputFolder')} title={t('app.openOutputFolder')}><I.folder /></button>
      </div>
      <section className="sec">
        <div className="file-row">
          <I.score />
          <select aria-label={t('app.format')} value={format} onChange={(e) => setFormat(e.target.value)}>
            {files.map((f) => <option key={f} value={f}>{FORMAT_NAMES[f.split('.').pop()!] ?? f}</option>)}
          </select>
          {format && <a className="btn primary" href={fileUrl(format)} download={`${project.meta.name.trim().replace(/[<>:"/\\|?*\u0000-\u001f]/g, '_') || 'input'}${format.slice(format.lastIndexOf('.'))}`}>
            <I.download />{t('app.download')}</a>}
        </div>
        {advanced && gp && (
          gp.error ? <div className="msg bad"><I.error />{t('app.gpFailed', { error: gp.error })}</div>
            : gp.verified ? <p className="note"><I.ok size={14} className="good" />{t('app.gpVerified', { version: gp.alphatab, count: gp.notes_written })}</p>
              : <ul className="warns">{gp.mismatches.map((m: string, i: number) => <li key={i}><I.warn size={14} />{m}</li>)}</ul>
        )}
      </section>
      {advanced && <section className="sec">
        <div className="sec-h"><I.file /><span className="sec-t">{t('app.records')}</span></div>
        <ul className="exports">
          {record(<I.cpu />, t('app.records'), 'manifest.json')}
          {record(<I.ok />, t('app.qaResults'), 'qa.json')}
        </ul>
      </section>}
      <Hint icon={<I.lock size={14} />} text={t('app.exportLicense')} />
    </>
  );
}

function AboutPage({ info }: { info: Info }) {
  const [doctor, setDoctor] = useState<any>(null);
  const [doctorError, setDoctorError] = useState<string | null>(null);
  const advanced = useAdvanced();
  useEffect(() => { api.doctor().then(setDoctor).catch((e) => setDoctorError(errText(e))); }, []);
  const statusIcon = (s: string) => (s === 'ok' ? <I.ok className="good" /> : s === 'warn' ? <I.warn className="warn" /> : <I.error className="bad" />);
  return (
    <>
      <div className="view-h"><h1>{t('app.about')}</h1></div>
      <section className="sec">
        <button className="show-row file-row" role="switch" aria-checked={advanced} onClick={() => setAdvanced(!advanced)}>
          <I.sliders /><span>{t('common.advanced')}</span><Hint text={t('app.advancedTip')} />
          <span className="spacer" /><span className={`sw ${advanced ? 'on' : ''}`} aria-hidden />
        </button>
        <LanguagePicker />
      </section>
      <section className="sec plain">
        <p className="lead">{tn('app.aboutLead', { name: <b>BandScribe {info.version}</b> })}</p>
        <p className="note"><I.lock size={14} />{t('app.nonCommercialNote')}</p>
      </section>
      <ContributionSettings />
      <SharedSettings />
      {advanced && <section className="sec">
        <div className="sec-h"><I.cpu /><span className="sec-t">{t('app.modelsLicenses')}</span></div>
        <table className="tbl">
          <thead><tr><th>{t('app.colModel')}</th><th>{t('app.colTask')}</th><th>{t('app.colStatus')}</th><th>{t('app.colCode')}</th><th>{t('app.colWeights')}</th><th /></tr></thead>
          <tbody>
            {info.models.map((m) => (
              <tr key={m.id}>
                <td>{m.name}<div className="dim small">{m.version ?? ''}</div></td>
                <td>{m.task}</td>
                <td>{m.status}{m.gated && <span className="dim" title={t('app.gatedTip')}> <I.lock size={12} /></span>}</td>
                <td>{m.license_code ?? <span className="dim">{t('app.unconfirmed')}</span>}</td>
                <td>{m.license_weights
                  ? <span className={m.non_commercial ? 'warn' : ''}>{m.license_weights}{m.non_commercial ? t('app.nonCommercialTag') : ''}</span>
                  : <span className="dim">{t('app.unconfirmed')}</span>}
                  {m.license_note && <div className="dim small">{m.license_note}</div>}</td>
                <td className="r">{m.source_urls.slice(0, 1).map((u) => (
                  <a key={u} className="tbtn sm" href={u} target="_blank" rel="noreferrer" aria-label={t('app.source')} title={u}><I.right size={14} /></a>
                ))}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </section>}
      {advanced && <section className="sec">
        <div className="sec-h"><I.settings /><span className="sec-t">{t('app.doctor')}</span></div>
        {doctorError ? <div className="msg bad"><I.error />{doctorError}</div> : !doctor ? <div className="dim">{t('app.checking')}</div> : (
          <ul className="checklist">
            {doctor.checks.map((c: any) => (
              <li key={c.name}>
                <span className="cl-i" title={c.status}>{statusIcon(c.status)}</span>
                <span className="cl-n">{c.name}</span>
                <span className="cl-s">{c.summary}{c.hint && c.status !== 'ok' ? <span className="dim small">{c.hint}</span> : null}</span>
              </li>
            ))}
          </ul>
        )}
      </section>}
    </>
  );
}
