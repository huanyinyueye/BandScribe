import React from 'react';
import { createRoot } from 'react-dom/client';
import './shared/styles.css';
import { installTooltips } from './shared/tooltip';

installTooltips();
const root = createRoot(document.getElementById('root')!);
const desktop = new URLSearchParams(location.search).has('desktop');
const entry = desktop
  ? import('./app/DesktopPanel').then(({ DesktopPanel }) => DesktopPanel)
  : import('./app/App').then(({ App }) => App);

void entry.then((View) => root.render(<React.StrictMode><View /></React.StrictMode>));
