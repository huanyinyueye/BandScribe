import type { ReactNode } from 'react';
import { I } from './icons';

// A how-to that stays off the page: an icon whose words show on hover (shared/tooltip.ts) and to screen readers.
export function Hint({ text, icon }: { text: string; icon?: ReactNode }) {
  return <span className="hint" role="img" aria-label={text} title={text}>{icon ?? <I.info size={14} />}</span>;
}
