import { useState } from 'react';
import { Lang, normalizeLang, savedLangChoice, setLang, t } from './i18n';
import { Hint } from './Hint';

// The browser shell's language switch; the desktop shell has its own in 設定 and sends the choice.
export function LanguagePicker() {
  const [choice, setChoice] = useState<'' | Lang>(savedLangChoice);
  const change = (value: '' | Lang) => {
    setChoice(value);
    setLang(value || normalizeLang(navigator.language) || 'zh-TW', value);
  };
  return (
    <label className="show-row file-row">
      <span>{t('common.language')}</span><Hint text={t('common.languageTip')} />
      <span className="spacer" />
      <select value={choice} onChange={(e) => change(e.target.value as '' | Lang)}>
        <option value="">{t('common.languageSystem')}</option>
        <option value="zh-TW">{t('common.languageZh')}</option>
        <option value="en">{t('common.languageEn')}</option>
      </select>
    </label>
  );
}
