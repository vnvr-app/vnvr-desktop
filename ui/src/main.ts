// Apply the stored theme before the first render, so the window does not flash.
try {
  const th = localStorage.getItem('vnvr.theme');
  if (th === 'dark' || th === 'light') document.documentElement.dataset.theme = th;
} catch {
  // Storage disabled: follow the OS until settings load.
}

import './styles/fonts-local.css';
import './styles/tokens.css';
import './styles/components.css';
import './styles/app.css';
import { mount } from 'svelte';
import App from './App.svelte';
import WebRoot from './components/web/WebRoot.svelte';
import { isWeb } from './core/platform.ts';

mount(isWeb ? WebRoot : App, { target: document.getElementById('app')! });
