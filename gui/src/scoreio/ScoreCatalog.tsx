import { useEffect, useRef, useState } from 'react';
import { api, type CatalogScore } from '../shared/api';
import { I } from '../shared/icons';
import { Hint } from '../shared/Hint';
import { t } from '../shared/i18n';

export default function ScoreCatalog({ disabled, onOpen }: {
  disabled: boolean;
  onOpen: (score: CatalogScore) => Promise<void>;
}) {
  const [query, setQuery] = useState('');
  const [results, setResults] = useState<CatalogScore[] | null>(null);
  const [error, setError] = useState('');
  const [searching, setSearching] = useState(false);
  const request = useRef<AbortController | null>(null);
  useEffect(() => () => request.current?.abort(), []);

  async function search() {
    const term = query.trim();
    if (!term || request.current) return;
    const controller = new AbortController();
    request.current = controller;
    setSearching(true);
    setResults(null);
    setError('');
    try {
      setResults(await api.searchScoreCatalog(term, controller.signal));
    } catch (failure) {
      if (!controller.signal.aborted) setError(failure instanceof Error ? failure.message : t('scoreio.catalogFailed'));
    } finally {
      request.current = null;
      if (!controller.signal.aborted) setSearching(false);
    }
  }

  return (
    <details className="sec setup-section">
      <summary>{t('scoreio.catalogSummary')} <Hint text={t('scoreio.catalogHint')} /></summary>
      <form className="actions" onSubmit={(event) => { event.preventDefault(); void search(); }}>
        <label htmlFor="catalog-query">{t('scoreio.catalogQuery')}</label>
        <input id="catalog-query" type="search" value={query} maxLength={120}
          onChange={(event) => setQuery(event.target.value)} />
        <button className="btn" disabled={!query.trim() || searching} type="submit">
          {searching ? t('scoreio.catalogSearching') : t('scoreio.catalogSearch')}
        </button>
        <a href={`https://www.songsterr.com/?pattern=${encodeURIComponent(query.trim())}`} target="_blank" rel="noreferrer">
          {t('scoreio.songsterr')}
        </a>
      </form>
      {error && <p className="msg bad" role="alert"><I.error />{error}</p>}
      {results?.length === 0 && <p className="note" role="status">{t('scoreio.catalogEmpty')}</p>}
      {!!results?.length && (
        <div aria-label={t('scoreio.catalogResults')}>
          {results.slice(0, 12).map((score) => (
            <div className="actions" key={score.id}>
              <strong>{score.title}</strong>
              <span>{[score.composer, score.instrument].filter(Boolean).join(' · ')}</span>
              <a href={`https://www.mutopiaproject.org/cgibin/piece-info.cgi?id=${score.id}`} target="_blank" rel="noreferrer">
                {score.license}
              </a>
              <button className="btn" type="button" disabled={disabled} onClick={() => void onOpen(score)}>
                {t('scoreio.openPdf')}
              </button>
            </div>
          ))}
          {results.length === 12 && <p className="note">{t('scoreio.catalogTop', { n: 12 })}</p>}
        </div>
      )}
    </details>
  );
}
