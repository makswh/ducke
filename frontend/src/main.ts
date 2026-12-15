import './app.css'
import { mount } from 'svelte'
import App from './App.svelte'

// Safe dev-mock when running in a standalone browser outside Wails WebView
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
      const app = (window as any)?.go?.main?.App;
      if (app && typeof app.LogMessage === 'function') {
        app.LogMessage('ERROR', 'FrontendCrash', `Unhandled Promise Rejection: ${msg}`);
      }
    } catch {}
  });

  window.addEventListener('error', (event) => {
    const err = event.error;
    const msg = err?.stack || `${event.message} at ${event.filename}:${event.lineno}:${event.colno}`;
    console.error('[Frontend Error]', msg);
    try {
      const app = (window as any)?.go?.main?.App;
      if (app && typeof app.LogMessage === 'function') {
        app.LogMessage('ERROR', 'FrontendCrash', `Uncaught Error: ${msg}`);
      }
    } catch {}
  });

  if (!(window as any).runtime) {
    (window as any).runtime = {
      EventsOn: () => () => {},
      EventsOnMultiple: () => () => {},
      EventsOnce: () => () => {},
      EventsOff: () => {},
      EventsOffAll: () => {},
      EventsEmit: () => {},
      LogPrint: console.log,
      BrowserOpenURL: (url: string) => window.open(url, '_blank'),
      WindowReload: () => window.location.reload(),
    };
  }
  if (!(window as any).go) {
    (window as any).go = { main: { App: {} } };
  }
}

const app = mount(App, {
  target: document.getElementById('app')!
})

export default app
