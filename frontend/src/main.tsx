import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
// Fonts are bundled locally (no CDN), per the @ha/ui consumer contract:
// Inter for UI text, JetBrains Mono for numbers, paths and log output.
import '@fontsource/inter/400.css';
import '@fontsource/inter/500.css';
import '@fontsource/inter/600.css';
import '@fontsource/inter/700.css';
import '@fontsource/jetbrains-mono/400.css';
import '@fontsource/jetbrains-mono/600.css';
import './index.css';
import './i18n';
import { BrowserRouter } from 'react-router-dom';
import App from './App';

// 顶层视图改由路由驱动（原先是 App 内部 useState）：刷新、前进后退、
// 直接贴地址都能落到同一个界面，镜像专区/交付/快照才有可分享的入口。
createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <BrowserRouter>
      <App />
    </BrowserRouter>
  </StrictMode>,
);
