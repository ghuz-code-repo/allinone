// Minimal typing for the Telegram Mini App SDK loaded from telegram-web-app.js.
interface TelegramWebApp {
  initData: string;
  initDataUnsafe: { user?: { language_code?: string } };
  colorScheme?: "light" | "dark";
  onEvent?(event: "themeChanged", cb: () => void): void;
  ready(): void;
  expand(): void;
  close(): void;
  openTelegramLink(url: string): void;
  requestContact?(callback: (shared: boolean) => void): void; // Bot API 6.9+: the contact goes to the bot chat
  isVersionAtLeast?(version: string): boolean;
  HapticFeedback?: { notificationOccurred(type: "success" | "error" | "warning"): void };
}

declare global {
  interface Window {
    Telegram?: { WebApp?: TelegramWebApp };
  }
}

export const tg = (): TelegramWebApp | undefined => {
  const app = window.Telegram?.WebApp;
  return app && app.initData ? app : undefined;
};

export function initTelegram() {
  const app = tg();
  app?.ready();
  app?.expand();
  applyTheme();
  app?.onEvent?.("themeChanged", applyTheme);
  window.matchMedia?.("(prefers-color-scheme: dark)").addEventListener?.("change", applyTheme);
}

// One source of truth for light/dark: Telegram's scheme inside the Mini App, the OS setting elsewhere.
function applyTheme() {
  const scheme = tg()?.colorScheme ?? (window.matchMedia?.("(prefers-color-scheme: dark)").matches ? "dark" : "light");
  document.documentElement.dataset.theme = scheme;
}

export const haptic = (type: "success" | "error" | "warning") => tg()?.HapticFeedback?.notificationOccurred(type);
