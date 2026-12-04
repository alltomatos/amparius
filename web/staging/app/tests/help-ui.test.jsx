import { fireEvent, render, screen } from "@testing-library/preact";
import { expect, test } from "vitest";
import { openHelp } from "../../../control-plane/help.mjs";
import { ModuleShell } from "../src/ModuleShell.js";
import { screens } from "../src/screens.js";

test("T2 expõe a ajuda registrada sem navegar", () => {
  const original = location.href;
  render(<ModuleShell moduleId="financeiro" allowed={false} />);
  const button = screen.getByRole("button", { name: "Como obter acesso" });
  expect(screens.find(row => row.screenId === button.dataset.help).helpId).toBe("entitlement-modulo-bloqueado");
  fireEvent.click(button);
  expect(location.href).toBe(original);
});

test("painel apresenta esqueleto e mantém foco ao mostrar conteúdo", async () => {
  const trigger = document.createElement("button");
  document.body.append(trigger);
  let resolve;
  const load = () => new Promise(done => { resolve = done; });
  const prototype = HTMLDialogElement.prototype;
  const { showModal, close } = prototype;
  prototype.showModal = function () {
    this.open = true;
    this.querySelector("button").focus();
  };
  prototype.close = function () {
    this.open = false;
    this.dispatchEvent(new Event("close"));
  };
  try {
    openHelp({ id: "demo", trigger, locale: "pt-BR", load });
    expect(screen.getByText("Carregando ajuda…")).toBeVisible();
    resolve({ status: "ready", page: {
      title: "Guia", locale: "pt-BR", version: 1, updatedAt: "2026-12-04",
      sections: [{ heading: "Propósito", blocks: [{ type: "paragraph", spans: [{ t: "text", v: "<img>" }] }] }],
    } });
    expect(await screen.findByText("<img>")).toBeVisible();
    expect(screen.getByRole("button", { name: "Fechar" })).toHaveFocus();
    fireEvent.keyDown(window, { key: "Escape" });
    expect(trigger).toHaveFocus();
  } finally {
    prototype.showModal = showModal;
    prototype.close = close;
    trigger.remove();
  }
});
