import { useEffect, useRef, useState } from 'react';
import { getDocument, GlobalWorkerOptions, PDFDocumentProxy, RenderTask } from 'pdfjs-dist';
import workerUrl from 'pdfjs-dist/build/pdf.worker.min.mjs?url';
import { t } from '../shared/i18n';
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
      if (!cancelled) setError(t('scoreio.pdfOpenFailed'));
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
        setError(t('scoreio.pdfPageFailed'));
      }
    });
    return () => { cancelled = true; task?.cancel(); };
  }, [doc, page]);

  return (
    <>
      {error && <p className="msg bad" role="alert"><I.error />{error}</p>}
      {rendering && !error && <p className="note" role="status">{t('scoreio.readingPdf')}</p>}
      {doc && (
        <>
          <div className="convert-pdf-nav">
            <button className="btn" disabled={page <= 1} onClick={() => onPageChange(page - 1)}><I.left />{t('scoreio.prevPage')}</button>
            <span className="mono" aria-live="polite">{t('scoreio.pageOf', { page, total: doc.numPages })}</span>
            <button className="btn" disabled={page >= doc.numPages} onClick={() => onPageChange(page + 1)}>{t('scoreio.nextPage')}<I.right /></button>
          </div>
          <div className="convert-paper" hidden={rendering || !!error}>
            <canvas ref={paper} role="img" aria-label={t('scoreio.pdfPageN', { n: page })} />
          </div>
        </>
      )}
    </>
  );
}
