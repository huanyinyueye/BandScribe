import React from 'react';
import { createRoot } from 'react-dom/client';
import './styles.css';
import { installTooltips } from './tooltip';

installTooltips();
const root = createRoot(document.getElementById('root')!);
const desktop = new URLSearchParams(location.search).has('desktop');
const entry = desktop
  ? import('./DesktopPanel').then(({ DesktopPanel }) => DesktopPanel)
  : import('./App').then(({ App }) => App);

void entry.then((View) => root.render(<React.StrictMode><View /></React.StrictMode>));
