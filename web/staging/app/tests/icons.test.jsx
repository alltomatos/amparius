// Completude do mapa único de ícones (ADR 0052, decisão 1).
//
// Regra: todo módulo que o servidor pode devolver em visible-modules tem de ter
// um ícone em MODULE_ICONS, e todo nome do mapa tem de existir em ICONS. Um
// módulo novo sem entrada aqui falha o teste em vez de renderizar um espaço
// vazio (o wrapper <Icon> devolve null para nome desconhecido).
import { describe, expect, it } from "vitest";
import { render } from "@testing-library/preact";

import { ENTITLEMENT_MODULE_TO_UI, MODULE_DEFS } from "@/modules";
import { ICONS, MODULE_ICONS } from "@/icons";
import { Icon } from "@/components/icon";

function moduleIdsFromServer() {
  // ids da UI que podem sair de GET /v1/users/me/visible-modules, derivados do
  // mesmo mapa que a navegação usa (fonte única), mais os sempre visíveis.
  return new Set([
    ...Object.values(ENTITLEMENT_MODULE_TO_UI),
    ...MODULE_DEFS.filter((definition) => definition.alwaysVisible).map((definition) => definition.id),
  ]);
}

describe("mapa único de ícones", () => {
  it("todo módulo de visible-modules tem ícone declarado", () => {
    for (const id of moduleIdsFromServer()) {
      expect(MODULE_ICONS[id], `módulo "${id}" sem entrada em MODULE_ICONS`).toBeTruthy();
    }
  });

  it("todo módulo de MODULE_DEFS tem ícone (inclusive os ainda ocultos)", () => {
    for (const definition of MODULE_DEFS) {
      expect(MODULE_ICONS[definition.id], `módulo "${definition.id}" sem ícone`).toBeTruthy();
    }
  });

  it("todo nome usado em MODULE_ICONS existe no mapa de componentes", () => {
    for (const [moduleId, iconName] of Object.entries(MODULE_ICONS)) {
      expect(ICONS[iconName], `${moduleId} aponta para ícone inexistente "${iconName}"`).toBeTruthy();
    }
  });

  it("renderiza o SVG do lucide pelo nome, sem import direto na tela", () => {
    const { container } = render(<Icon name="wallet" size={24} />);
    const svg = container.querySelector("svg");
    expect(svg).not.toBeNull();
    expect(svg.getAttribute("width")).toBe("24");
    expect(svg.getAttribute("aria-hidden")).toBe("true");
  });

  it("vira imagem nomeada quando recebe label (controle só-ícone)", () => {
    const { container } = render(<Icon name="wallet" label="Financeiro" />);
    const svg = container.querySelector("svg");
    expect(svg.getAttribute("role")).toBe("img");
    expect(svg.getAttribute("aria-label")).toBe("Financeiro");
    expect(svg.getAttribute("aria-hidden")).toBeNull();
  });

  it("nome desconhecido não inventa ícone", () => {
    const { container } = render(<Icon name="nao-existe" />);
    expect(container.querySelector("svg")).toBeNull();
  });
});
