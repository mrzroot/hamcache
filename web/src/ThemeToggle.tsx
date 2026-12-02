import { useEffect } from 'react';
import type { Lang } from './i18n';

export type ThemeMode = 'auto' | 'light' | 'dark';

interface Props {
  lang: Lang;
  mode: ThemeMode;
  onChange: (next: ThemeMode) => void;
}

const NEXT_MODE: Record<ThemeMode, ThemeMode> = {
  auto: 'light',
  light: 'dark',
  dark: 'auto',
};

const LABELS: Record<Lang, Record<ThemeMode, string>> = {
  en: {
    auto: 'Theme: automatic, follows your system. Click for light',
    light: 'Theme: light. Click for dark',
    dark: 'Theme: dark. Click for automatic',
  },
  fa: {
    auto: 'پوسته: خودکار (مطابق سیستم). برای حالت روشن کلیک کنید',
    light: 'پوسته: روشن. برای حالت تیره کلیک کنید',
    dark: 'پوسته: تیره. برای حالت خودکار کلیک کنید',
  },
};

export function resolveTheme(mode: ThemeMode): 'light' | 'dark' {
  if (mode === 'light' || mode === 'dark') return mode;
  return typeof window !== 'undefined' &&
    window.matchMedia &&
    window.matchMedia('(prefers-color-scheme: dark)').matches
    ? 'dark'
    : 'light';
}

export function applyThemeAttributes(mode: ThemeMode): void {
  const root = document.documentElement;
  const resolved = resolveTheme(mode);
  root.setAttribute('data-theme', resolved);
  root.setAttribute('data-theme-mode', mode === 'auto' ? 'system' : mode);
  root.style.colorScheme = resolved;
}

function ensureViewTransitionCss(): void {
  if (document.getElementById('mrz-vt-css')) return;
  const style = document.createElement('style');
  style.id = 'mrz-vt-css';
  style.textContent =
    'html.vt-theme::view-transition-old(root),html.vt-theme::view-transition-new(root){animation:none;mix-blend-mode:normal}' +
    'html.vt-theme::view-transition-old(root){z-index:1}' +
    'html.vt-theme::view-transition-new(root){z-index:2}' +
    'html.theme-anim *,html.theme-anim *::before,html.theme-anim *::after{transition:background-color .5s ease,color .5s ease,border-color .5s ease,fill .5s ease,stroke .5s ease,box-shadow .5s ease!important}' +
    '@media (prefers-reduced-motion:reduce){html.vt-theme::view-transition-group(*),html.vt-theme::view-transition-old(*),html.vt-theme::view-transition-new(*){animation-duration:.01ms!important}}';
  document.head.appendChild(style);
}

export function ThemeToggle({ lang, mode, onChange }: Props) {
  useEffect(() => {
    applyThemeAttributes(mode);
    if (mode !== 'auto' || !window.matchMedia) return;
    const mq = window.matchMedia('(prefers-color-scheme: dark)');
    const onSystemChange = () => applyThemeAttributes('auto');
    mq.addEventListener('change', onSystemChange);
    return () => mq.removeEventListener('change', onSystemChange);
  }, [mode]);

  const handleClick = (event: React.MouseEvent<HTMLButtonElement>) => {
    const domMode = document.documentElement.getAttribute("data-theme-mode");
    const liveMode: ThemeMode = domMode === "light" || domMode === "dark" ? domMode : domMode === "system" ? "auto" : mode;
    const next = NEXT_MODE[liveMode];
    const currentResolved = document.documentElement.getAttribute('data-theme');
    const nextResolved = resolveTheme(next);
    const reduced =
      window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    const button = event.currentTarget;

    if (reduced || document.hidden || nextResolved === currentResolved || !button.getBoundingClientRect) {
      applyThemeAttributes(next);
      onChange(next);
      return;
    }

    ensureViewTransitionCss();
    const rect = button.getBoundingClientRect();
    const x = rect.left + rect.width / 2;
    const y = rect.top + rect.height / 2;
    const radius = Math.hypot(
      Math.max(x, window.innerWidth - x),
      Math.max(y, window.innerHeight - y),
    );
    const root = document.documentElement;
    const docWithVt = document as Document & {
      startViewTransition?: (cb: () => void) => {
        ready: Promise<void>;
        finished: Promise<void>;
      };
    };

    if (docWithVt.startViewTransition && !root.classList.contains('vt-theme')) {
      root.classList.add('vt-theme');
      const done = () => root.classList.remove('vt-theme');
      try {
        const transition = docWithVt.startViewTransition(() => {
          applyThemeAttributes(next);
          onChange(next);
        });
        transition.ready
          .then(() => {
            root.animate(
              {
                clipPath: [
                  `circle(0px at ${x}px ${y}px)`,
                  `circle(${radius}px at ${x}px ${y}px)`,
                ],
              },
              {
                duration: 650,
                easing: 'cubic-bezier(.65,0,.35,1)',
                pseudoElement: '::view-transition-new(root)',
              },
            );
          })
          .catch(() => {});
        transition.finished.then(done, done);
        return;
      } catch {
        done();
      }
    }

    root.classList.add('theme-anim');
    window.setTimeout(() => root.classList.remove('theme-anim'), 650);
    applyThemeAttributes(next);
    onChange(next);
  };

  const title = LABELS[lang][mode];
  return (
    <button
      type="button"
      className="mrz-tt"
      data-theme-toggle=""
      aria-label={title}
      title={title}
      onClick={handleClick}
    >
      <svg className="i-sun" viewBox="0 0 24 24" aria-hidden="true">
        <g fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round">
          <circle cx="12" cy="12" r="4" />
          <path d="M12 2.5v2M12 19.5v2M4.6 4.6 6 6M18 18l1.4 1.4M2.5 12h2M19.5 12h2M4.6 19.4 6 18M18 6l1.4-1.4" />
        </g>
      </svg>
      <svg className="i-moon" viewBox="0 0 24 24" aria-hidden="true">
        <path
          fill="none"
          stroke="currentColor"
          strokeWidth="1.9"
          strokeLinejoin="round"
          d="M20 14.5A8 8 0 0 1 9.5 4a8 8 0 1 0 10.5 10.5Z"
        />
      </svg>
    </button>
  );
}
