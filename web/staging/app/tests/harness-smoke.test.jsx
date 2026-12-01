import { describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/preact";

// Smoke do harness (ADR 0052, decisão 9): Vitest + jsdom +
// @testing-library/preact funcionando com JSX automático sobre preact.
describe("harness de componente", () => {
  it("renderiza um elemento e o encontra pelo nome acessível", () => {
    render(<button type="button">Amparius</button>);
    expect(screen.getByRole("button", { name: "Amparius" })).toBeInTheDocument();
  });
});
