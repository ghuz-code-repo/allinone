import React from "react";
import ReactDOM from "react-dom/client";
import "./styles.css";
import { ResidentApp } from "./resident/ResidentApp";
import { WorkerApp } from "./worker/WorkerApp";
import { StaffApp } from "./staff/StaffApp";
import { SignIn } from "./components/StaffLogin";
import { initTelegram } from "./lib/telegram";
import { getUiLang, loadTextOverrides, t } from "./lib/i18n";

initTelegram();

// Three apps in one bundle, chosen by path: /app (resident Mini App), /worker, /admin. Any other address is the staff sign-in.
function Root() {
  const path = window.location.pathname;
  if (path.startsWith("/app")) return <div className="touch"><ResidentApp /></div>;
  if (path.startsWith("/worker")) return <div className="touch"><WorkerApp /></div>;
  if (path.startsWith("/admin")) return <StaffApp />;
  return <SignIn />;
}

// ErrorBoundary shows the error instead of a blank page when a screen crashes.
class ErrorBoundary extends React.Component<{ children: React.ReactNode }, { error: Error | null }> {
  state = { error: null as Error | null };
  static getDerivedStateFromError(error: Error) {
    return { error };
  }
  componentDidCatch(error: Error) {
    console.error(error);
  }
  render() {
    if (!this.state.error) return this.props.children;
    const lang = getUiLang();
    return (
      <div className="page narrow">
        <p className="error">{t(lang, "crashed")}</p>
        <pre className="hint" style={{ whiteSpace: "pre-wrap" }}>{this.state.error.message}</pre>
        <button onClick={() => window.location.reload()}>{t(lang, "reload")}</button>
      </div>
    );
  }
}

// The admin may have edited the resident app texts: fetch them first (short timeout), then render.
const appArea = window.location.pathname.startsWith("/app");
(appArea ? loadTextOverrides() : Promise.resolve()).finally(() =>
  ReactDOM.createRoot(document.getElementById("root")!).render(
    <React.StrictMode>
      <ErrorBoundary>
        <Root />
      </ErrorBoundary>
    </React.StrictMode>,
  ),
);
