import type { ReactNode } from 'react';

// Same 16px grid and stroke as icons.tsx.
type P = { size?: number; className?: string };
function S({ size = 16, className, children }: P & { children: ReactNode }) {
  return (
    <svg viewBox="0 0 16 16" width={size} height={size} className={className} aria-hidden="true" focusable="false"
      fill="none" stroke="currentColor" strokeWidth={1.5} strokeLinecap="round" strokeLinejoin="round">
      {children}
    </svg>
  );
}

const lines = (top: number, count: number, gap: number) =>
  Array.from({ length: count }, (_, i) => `M2 ${top + i * gap}h12`).join('');

export const PdfIcons = {
  pdf: (p: P) => <S {...p}><path d="M4 1.75h5.5l3 3v9.5H4zM9.5 1.75v3h3" /><path d="M6 8.5h4M6 11h4" /></S>,
  print: (p: P) => <S {...p}><path d="M4.5 5.5V2h7v3.5M4.5 11.5h-2V6.75a1.25 1.25 0 0 1 1.25-1.25h8.5a1.25 1.25 0 0 1 1.25 1.25v4.75h-2" /><path d="M4.5 9.5h7v4.5h-7z" /></S>,
  staffTab: (p: P) => <S {...p}><g strokeWidth={1}><path d={lines(2.5, 3, 2)} /><path d={lines(10, 3, 2)} /></g></S>,
  staff: (p: P) => <S {...p}><g strokeWidth={1}><path d={lines(3, 5, 2.5)} /></g><ellipse cx="7" cy="9.25" rx="1.8" ry="1.25" fill="currentColor" stroke="none" /></S>,
  tab: (p: P) => <S {...p}><g strokeWidth={1}><path d={lines(3, 4, 3.33)} /></g><path d="M6.5 5v6M5 5h3" strokeWidth={1.25} /></S>,
  numbered: (p: P) => <S {...p}><path d="M3 5.5 4.5 4v8M7.5 5.25a1.5 1.5 0 0 1 3 .25c0 1.5-3 3.5-3 6.5h3" /><circle cx="13" cy="5.5" r=".6" fill="currentColor" stroke="none" /></S>,
};
