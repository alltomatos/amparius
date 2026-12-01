// CW-02 (home) e CW-05/CW-06 (barra de ícones): a mesma lista, o mesmo mapa
// de ícones e a regra de rótulo 600–959 px. Nenhum segundo conjunto de ícones.
import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/preact";
import userEvent from "@testing-library/user-event";

import { Home } from "@/Home";
import { ModuleGrid } from "@/ModuleGrid";
import { ModuleIconBar, MODULE_LABEL_CLASS } from "@/ModuleIconBar";
import { visibleModules } from "@/modules";

const MODULES = visibleModules(["finance", "funeral", "catalog"]);

describe("home (CW-02)", () => {
  it("mostra só os módulos liberados, com o nome do módulo em cada card", () => {
    render(<Home status="success" modules={MODULES} onSelect={() => {}} onRetry={() => {}} />);

    expect(screen.getByRole("heading", { name: "Módulos disponíveis" })).toBeInTheDocument();
    for (const module of MODULES) {
      expect(screen.getByRole("button", { name: module.label })).toBeInTheDocument();
    }
    expect(screen.queryByRole("button", { name: "Estoque" })).toBeNull();
  });

  it("loading usa o mesmo grid e anuncia que está carregando", () => {
    render(<Home status="loading" modules={[]} onSelect={() => {}} onRetry={() => {}} />);
    expect(screen.getByLabelText("Carregando módulos")).toHaveAttribute("aria-busy", "true");
  });

  it("erro mostra retry que dispara a nova carga", async () => {
    const user = userEvent.setup();
    const onRetry = vi.fn();
    render(<Home status="error" modules={[]} onSelect={() => {}} onRetry={onRetry} />);

    await user.click(screen.getByRole("button", { name: "Tentar novamente" }));
    expect(onRetry).toHaveBeenCalledTimes(1);
  });

  it("vazio explica que nenhum módulo foi liberado", () => {
    render(<Home status="success" modules={[]} onSelect={() => {}} onRetry={() => {}} />);
    expect(screen.getByRole("status")).toHaveTextContent("Nenhum módulo liberado");
  });

  it("clique no card navega pelo id do módulo", async () => {
    const user = userEvent.setup();
    const onSelect = vi.fn();
    render(<ModuleGrid status="success" modules={MODULES} onSelect={onSelect} />);

    await user.click(screen.getByRole("button", { name: "Financeiro" }));
    expect(onSelect).toHaveBeenCalledWith("financeiro");
  });
});

describe("barra de ícones (CW-05/CW-06)", () => {
  it("rótulo visível ≥960 e <600; só tooltip em 600–959", () => {
    // A regra é uma classe Tailwind empilhada: esconde só na faixa 600–959.
    expect(MODULE_LABEL_CLASS).toContain("min-[600px]");
    expect(MODULE_LABEL_CLASS).toContain("max-[959px]");
    expect(MODULE_LABEL_CLASS).toContain("sr-only");
  });

  it.each(["top", "sidebar"])("modo %s usa a mesma lista e o mesmo mapa de ícones", (mode) => {
    render(<ModuleIconBar modules={MODULES} activeModule="financeiro" mode={mode} onSelect={() => {}} />);

    const nav = screen.getByRole("navigation", { name: "Módulos" });
    const buttons = [...nav.querySelectorAll("button")];
    expect(buttons.map((button) => button.getAttribute("aria-label"))).toEqual(
      MODULES.map((module) => module.label),
    );
    // Todo controle só-ícone tem nome acessível e tooltip.
    for (const button of buttons) {
      expect(button.getAttribute("aria-label")).toBeTruthy();
      expect(button.getAttribute("title")).toBeTruthy();
      expect(button.querySelector("svg")).not.toBeNull();
    }
    expect(nav.querySelector('[aria-current="page"]')).toHaveAttribute("aria-label", "Financeiro");
  });

  it("o rótulo de cada item carrega a regra de faixa (nada de rótulo sempre visível)", () => {
    render(<ModuleIconBar modules={MODULES} activeModule={null} mode="top" onSelect={() => {}} />);
    const nav = screen.getByRole("navigation", { name: "Módulos" });
    for (const label of nav.querySelectorAll("button > span")) {
      expect(label.className).toContain(MODULE_LABEL_CLASS);
    }
  });
});
