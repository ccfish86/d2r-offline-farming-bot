import { render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { AppErrorBoundary } from "./ErrorBoundary";

function Boom(): never {
  throw new Error("simulierter Renderfehler");
}

describe("AppErrorBoundary", () => {
  beforeEach(() => {
    vi.spyOn(console, "error").mockImplementation(() => {});
  });

  it("zeigt statt eines schwarzen Fensters den Crash-Hinweis mit der Fehlermeldung", () => {
    render(<AppErrorBoundary><Boom /></AppErrorBoundary>);
    expect(screen.getByText("Die Oberfläche ist abgestürzt")).toBeInTheDocument();
    expect(screen.getByText(/simulierter Renderfehler/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Neu laden" })).toBeInTheDocument();
  });

  it("rendert Kinder unverändert, solange kein Fehler geworfen wird", () => {
    render(<AppErrorBoundary><p>intakt</p></AppErrorBoundary>);
    expect(screen.getByText("intakt")).toBeInTheDocument();
  });
});
