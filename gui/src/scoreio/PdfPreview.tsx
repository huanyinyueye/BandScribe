import { useEffect, useRef, useState } from 'react';
import { getDocument, GlobalWorkerOptions, PDFDocumentProxy, RenderTask } from 'pdfjs-dist';
import workerUrl from 'pdfjs-dist/build/pdf.worker.min.mjs?url';
import { I } from '../shared/icons';

GlobalWorkerOptions.workerSrc = workerUrl;

export default function PdfPreview({ file, page, onPageChange }: {
  file: File; page: number; onPageChange: (page: number) => void;
}) {
  const [doc, setDoc] = useState<PDFDocumentProxy | null>(null);
  const [rendering, setRendering] = useState(true);
  const [error, setError] = useState('');
  const paper = useRef<HTMLCanvasElement>(null);

  useEffect(() => {
    let cancelled = false;
    let loading: ReturnType<typeof getDocument> | undefined;
    void file.arrayBuffer().then((data) => {
      if (cancelled) return;
      const resources = new URL('/pdf/', location.href);
      loading = getDocument({
        data,
        cMapUrl: new URL('cmaps/', resources).href,
        iccUrl: new URL('iccs/', resources).href,
        standardFontDataUrl: new URL('standard_fonts/', resources).href,
        wasmUrl: new URL('wasm/', resources).href,
      });
      return loading.promise;
    }).then((pdf) => {
      if (!cancelled && pdf) setDoc(pdf);
    }).catch(() => {
      if (!cancelled) setError('無法開啟 PDF。請確認檔案完整且未加密。');
    });
    return () => { cancelled = true; void loading?.destroy(); };
  }, [file]);

  useEffect(() => {
    if (!doc) return;
    const canvas = paper.current;
    if (!canvas) return;
    let cancelled = false;
    let task: RenderTask | undefined;
    setRendering(true);
    setError('');
    void doc.getPage(page).then((sheet) => {
      if (cancelled) return;
      const base = sheet.getViewport({ scale: 1 });
      const viewport = sheet.getViewport({ scale: Math.min(2, 1500 / Math.max(base.width, base.height)) });
      canvas.width = Math.ceil(viewport.width);
      canvas.height = Math.ceil(viewport.height);
      task = sheet.render({ canvas, viewport });
      return task.promise;
    }).then(() => {
      if (!cancelled) setRendering(false);
    }).catch(() => {
      if (!cancelled) {
        setRendering(false);
        setError('無法顯示此頁。');
      }
    });
    return () => { cancelled = true; task?.cancel(); };
  }, [doc, page]);

  return (
    <>
      {error && <p className="msg bad" role="alert"><I.error />{error}</p>}
      {rendering && !error && <p className="note" role="status">正在讀取 PDF…</p>}
      {doc && (
        <>
          <div className="convert-pdf-nav">
            <button className="btn" disabled={page <= 1} onClick={() => onPageChange(page - 1)}><I.left />上一頁</button>
            <span className="mono" aria-live="polite">第 {page} 頁，共 {doc.numPages} 頁</span>
            <button className="btn" disabled={page >= doc.numPages} onClick={() => onPageChange(page + 1)}>下一頁<I.right /></button>
          </div>
          <div className="convert-paper" hidden={rendering || !!error}>
            <canvas ref={paper} role="img" aria-label={`PDF 第 ${page} 頁`} />
          </div>
        </>
      )}
    </>
  );
}
