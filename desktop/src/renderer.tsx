import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import './index.css';
import './app.css';
import { App } from './App';
import { startAppearance } from './appearance';

const onAppearance = startAppearance(window.rift.setZoom);

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <App onAppearance={onAppearance} />
  </StrictMode>,
);
