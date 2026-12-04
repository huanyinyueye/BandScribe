import type * as alphaTab from '@coderline/alphatab';
import { t } from '../shared/i18n';

export function normalizeSinglePassRepeat(score: alphaTab.model.Score, engine: typeof alphaTab): alphaTab.model.Score {
  const bars = score.masterBars;
  const closing = bars.findIndex((bar) => bar.repeatCount === 1);
  if (closing < 0) return score;

  let hasOpening = false;
  for (const [index, bar] of bars.entries()) {
    if (bar.alternateEndings !== 0 || bar.directions?.size) {
      throw new Error(t('review.repeatConflictJump', { bar: closing + 1, other: index + 1 }));
    }
    if ((index !== closing && bar.repeatCount !== 0) || (bar.isRepeatStart && (hasOpening || index > closing))) {
      throw new Error(t('review.repeatConflictRepeat', { bar: closing + 1, other: index + 1 }));
    }
    hasOpening ||= bar.isRepeatStart;
  }

  const part = engine.model.JsonConverter.jsObjectToScore(engine.model.JsonConverter.scoreToJsObject(score));
  for (const bar of part.masterBars) bar.isRepeatStart = false;
  part.masterBars[closing].repeatCount = 0;
  part.rebuildRepeatGroups();
  return part;
}
