import { useEffect, useRef, useState } from 'react';
import { api, type CatalogScore } from '../shared/api';
import { I } from '../shared/icons';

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
      if (!controller.signal.aborted) setError(failure instanceof Error ? failure.message : '無法搜尋譜庫。');
    } finally {
      request.current = null;
      if (!controller.signal.aborted) setSearching(false);
    }
  }

  return (
    <details className="sec setup-section">
      <summary>手邊沒有譜？找樂譜</summary>
      <p className="note">Mutopia 可搜尋公開授權的古典五線譜。搜尋時只會送出你輸入的關鍵字。</p>
      <form className="actions" onSubmit={(event) => { event.preventDefault(); void search(); }}>
        <label htmlFor="catalog-query">曲名或作曲家</label>
        <input id="catalog-query" type="search" value={query} maxLength={120}
          onChange={(event) => setQuery(event.target.value)} />
        <button className="btn" disabled={!query.trim() || searching} type="submit">
          {searching ? '正在找譜…' : '搜尋 Mutopia'}
        </button>
        <a href={`https://www.songsterr.com/?pattern=${encodeURIComponent(query.trim())}`} target="_blank" rel="noreferrer">
          到 Songsterr 找吉他與貝斯譜
        </a>
      </form>
      <p className="note">從其他網站取得可使用的 PDF、Guitar Pro 或 MusicXML 檔後，回到「匯入樂譜」開啟。</p>
      {error && <p className="msg bad" role="alert"><I.error />{error}</p>}
      {results?.length === 0 && <p className="note" role="status">沒有找到樂譜。試試原文曲名或只輸入作曲家姓氏。</p>}
      {!!results?.length && (
        <div aria-label="譜庫搜尋結果">
          {results.slice(0, 12).map((score) => (
            <div className="actions" key={score.id}>
              <strong>{score.title}</strong>
              <span>{[score.composer, score.instrument].filter(Boolean).join(' · ')}</span>
              <a href={`https://www.mutopiaproject.org/cgibin/piece-info.cgi?id=${score.id}`} target="_blank" rel="noreferrer">
                {score.license}
              </a>
              <button className="btn" type="button" disabled={disabled} onClick={() => void onOpen(score)}>
                打開 PDF
              </button>
            </div>
          ))}
          {results.length === 12 && <p className="note">顯示前 12 筆。可用更完整的曲名縮小範圍。</p>}
        </div>
      )}
    </details>
  );
}
