import type { ReactNode } from 'react';
import { I } from './icons';
import { SHOW_ITEMS, setShow, ShowKey, useShow } from './show';
import { t } from './i18n';

const ICON: Record<ShowKey, () => ReactNode> = {
  roll: () => <I.roll />, rollWave: () => <I.wave />, timeline: () => <I.wave />,
  stemWaves: () => <I.layers />, practice: () => <I.practice />,
};

// The 顯示 switches: one row each, on by default, remembered by shared/show.ts.
export function ShowSwitches({ only }: { only?: ShowKey[] }) {
  const show = useShow();
  return (
    <div className="pop-list show-list" role="group" aria-label={t('shared.showTools')}>
      {SHOW_ITEMS.filter((item) => !only || only.includes(item.key)).map((item) => (
        <button key={item.key} role="switch" aria-checked={show[item.key]} className="show-row"
          onClick={() => setShow(item.key, !show[item.key])}>
          {ICON[item.key]()}<span>{t(item.label)}</span><span className={`sw ${show[item.key] ? 'on' : ''}`} aria-hidden />
        </button>
      ))}
    </div>
  );
}
