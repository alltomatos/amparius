// Primitivos migrados do shadcn (ADR 0052, decisão 1/3): render, teclado e
// foco por componente, mais o teste de `ref` que expõe o bloqueio P1.
//
// O registry v4 é escrito para React 19, onde `ref` já é uma prop comum. Sob
// Preact, `ref` num componente de função NÃO chega ao DOM: o valor recebido é
// a instância interna do componente, sem `tagName`. Por isso Button, Input,
// Label e Card têm de usar `forwardRef` — este arquivo falha se alguém copiar
// um componente novo sem o passo de normalização.
import { createRef } from "preact";
import { useState } from "preact/hooks";
import { describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/preact";
import userEvent from "@testing-library/user-event";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Dialog, DialogContent, DialogDescription, DialogTitle, DialogTrigger } from "@/components/ui/dialog";

describe("Button", () => {
  it("encaminha ref para o <button> real (tagName BUTTON)", () => {
    const ref = createRef();
    render(<Button ref={ref}>Entrar</Button>);
    expect(ref.current).toBeInstanceOf(HTMLElement);
    expect(ref.current.tagName).toBe("BUTTON");
  });

  it("renderiza o texto, recebe foco com Tab e dispara com Enter", async () => {
    const user = userEvent.setup();
    const onClick = vi.fn();
    render(<Button onClick={onClick}>Entrar</Button>);

    await user.tab();
    const button = screen.getByRole("button", { name: "Entrar" });
    expect(button).toHaveFocus();

    await user.keyboard("{Enter}");
    expect(onClick).toHaveBeenCalledTimes(1);
  });

  it("mantém variante e tamanho como atributos de dados", () => {
    render(
      <Button variant="outline" size="sm">
        Voltar
      </Button>,
    );
    const button = screen.getByRole("button", { name: "Voltar" });
    expect(button).toHaveAttribute("data-variant", "outline");
    expect(button).toHaveAttribute("data-size", "sm");
  });
});

describe("Input", () => {
  it("encaminha ref para o <input> real (tagName INPUT)", () => {
    const ref = createRef();
    render(<Input ref={ref} aria-label="E-mail" />);
    expect(ref.current.tagName).toBe("INPUT");
  });

  it("aceita foco programático e digitação por teclado", async () => {
    const user = userEvent.setup();
    render(<Input aria-label="E-mail" autoComplete="email" type="email" />);
    const input = screen.getByLabelText("E-mail");

    input.focus();
    expect(input).toHaveFocus();
    await user.keyboard("marina@exemplo.test");
    expect(input).toHaveValue("marina@exemplo.test");
    expect(input).toHaveAttribute("autocomplete", "email");
  });
});

describe("Label", () => {
  it("encaminha ref para o <label> real (tagName LABEL)", () => {
    const ref = createRef();
    render(
      <>
        <Label ref={ref} for="campo-email">
          E-mail
        </Label>
        <Input id="campo-email" />
      </>,
    );
    expect(ref.current.tagName).toBe("LABEL");
  });

  it("associa ao campo e leva o foco ao clicar (teclado/acessibilidade)", async () => {
    const user = userEvent.setup();
    render(
      <>
        <Label for="campo-senha">Senha</Label>
        <Input id="campo-senha" type="password" />
      </>,
    );

    await user.click(screen.getByText("Senha"));
    expect(screen.getByLabelText("Senha")).toHaveFocus();
  });
});

describe("Card", () => {
  it("encaminha ref para o <div> real (tagName DIV)", () => {
    const ref = createRef();
    render(<Card ref={ref}>conteúdo</Card>);
    expect(ref.current.tagName).toBe("DIV");
  });

  it("não sequestra o foco: o Tab entra no campo interno do card", async () => {
    const user = userEvent.setup();
    render(
      <Card>
        <CardHeader>
          <CardTitle>Entrar</CardTitle>
        </CardHeader>
        <CardContent>
          <Input aria-label="E-mail" />
        </CardContent>
      </Card>,
    );

    await user.tab();
    expect(screen.getByLabelText("E-mail")).toHaveFocus();
  });
});

describe("Dialog (componente novo da fatia 5)", () => {
  it("DialogContent encaminha ref para o conteúdo real do diálogo", () => {
    const ref = createRef();
    render(
      <Dialog open>
        <DialogContent ref={ref}>
          <DialogTitle>Fechar caixa</DialogTitle>
          <DialogDescription>Confirme o valor contado.</DialogDescription>
        </DialogContent>
      </Dialog>,
    );
    expect(ref.current).toBeInstanceOf(HTMLElement);
    expect(ref.current.getAttribute("data-slot")).toBe("dialog-content");
  });

  it("diálogo tem nome acessível pelo título e devolve o foco ao gatilho ao fechar", async () => {
    const user = userEvent.setup();
    function Harness() {
      const [open, setOpen] = useState(false);
      return (
        <Dialog open={open} onOpenChange={setOpen}>
          <DialogTrigger asChild>
            <Button>Abrir caixa</Button>
          </DialogTrigger>
          <DialogContent>
            <DialogTitle>Abrir caixa</DialogTitle>
            <DialogDescription>Informe o valor de abertura.</DialogDescription>
          </DialogContent>
        </Dialog>
      );
    }
    render(<Harness />);

    const trigger = screen.getByRole("button", { name: "Abrir caixa" });
    await user.click(trigger);
    expect(screen.getByRole("dialog", { name: "Abrir caixa" })).toBeInTheDocument();

    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    await waitFor(() => expect(trigger).toHaveFocus());
  });
});
