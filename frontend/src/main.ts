import './app.css'
import { mount } from 'svelte'
import App from './App.svelte'
import { LogMessage } from '../bindings/gamevault/app'

if (typeof window !== 'undefined') {
  window.addEventListener('keydown', (e) => {
    if (e.key === 'F5' || (e.ctrlKey && (e.key === 'r' || e.key === 'R'))) {
      window.location.reload();
    }
  });

  // Global error listeners to forward unhandled errors to backend persistent logs
  window.addEventListener('unhandledrejection', (event) => {
    const reason = event.reason;
    const msg = reason?.stack || reason?.message || String(reason);
    console.error('[Frontend UnhandledRejection]', msg);
    try {
      void LogMessage('ERROR', 'FrontendCrash', `Unhandled Promise Rejection: ${msg}`);
    } catch {}
  });

  window.addEventListener('error', (event) => {
    const err = event.error;
    const msg = err?.stack || `${event.message} at ${event.filename}:${event.lineno}:${event.colno}`;
    console.error('[Frontend Error]', msg);
    try {
      void LogMessage('ERROR', 'FrontendCrash', `Uncaught Error: ${msg}`);
    } catch {}
  });
}

const app = mount(App, {
  target: document.getElementById('app')!
})

export default app
