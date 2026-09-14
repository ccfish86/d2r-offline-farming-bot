import { Component, type ErrorInfo, type ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { Button, StateMessage } from "./ui";

interface Props {
  children: ReactNode;
}

interface State {
  error: Error | null;
}

/**
 * AppErrorBoundary fängt Renderfehler der gesamten Oberfläche ab. Ohne diese Grenze entleert React bei einem
 * geworfenen Fehler den ganzen Baum und das Fenster bleibt schwarz zurück; hier wird der Fehler stattdessen
 * sichtbar gemeldet und ein Neuladen angeboten.
 */
export class AppErrorBoundary extends Component<Props, State> {
  state: State = { error: null };

  static getDerivedStateFromError(error: Error): State {
    return { error };
  }

  componentDidCatch(error: Error, info: ErrorInfo): void {
    console.error("Renderer crash.", error, info.componentStack);
  }

  render(): ReactNode {
    if (!this.state.error) return this.props.children;
    return <CrashPanel error={this.state.error} />;
  }
}

function CrashPanel({ error }: { error: Error }) {
  const { t } = useTranslation();
  return <main className="provisioning-shell">
    <StateMessage kind="error" title={t("app.crashTitle")}>{t("app.crashDetail", { message: error.message })}</StateMessage>
    <div className="inline-actions"><Button onClick={() => window.location.reload()}>{t("app.crashReload")}</Button></div>
  </main>;
}
