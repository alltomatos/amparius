import { expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/preact";
import Activation from "../src/Activation.jsx";

function setup(token = "fixture") {
  const completeActivation = vi.fn();
  const onAuthenticated = vi.fn();
  render(<Activation token={token} session={{ completeActivation }} onAuthenticated={onAuthenticated} />);
  return { completeActivation, onAuthenticated };
}

function submit(confirmation = "a") {
  fireEvent.input(screen.getByLabelText("Nova senha"), { target: { value: "a" } });
  fireEvent.input(screen.getByLabelText("Confirmar senha"), { target: { value: confirmation } });
  fireEvent.click(screen.getByRole("button", { name: "Ativar conta" }));
}

it("apresenta o link incompleto com foco e bloqueia o envio", () => {
  const { completeActivation } = setup("");
  expect(screen.getByRole("alert")).toHaveFocus();
  expect(completeActivation).not.toHaveBeenCalled();
});

it("reenvia a senha em memória com a empresa escolhida e autentica", async () => {
  const { completeActivation, onAuthenticated } = setup();
  completeActivation.mockResolvedValueOnce({ status: "company_selection_required", companies: [
    { id: "loja", legalName: "Loja", cnpj: "**.***.***/0001-**" },
    { id: "filial", legalName: "Filial" },
  ] }).mockResolvedValueOnce({ status: "authenticated", user: { email: "fixture@example.test" } });
  submit("b");
  expect(screen.getByRole("alert")).toHaveFocus();
  expect(completeActivation).not.toHaveBeenCalled();
  submit();
  fireEvent.click(await screen.findByRole("button", { name: "Filial" }));
  expect(completeActivation.mock.calls).toEqual([["fixture", "a", undefined], ["fixture", "a", "filial"]]);
  await vi.waitFor(() => expect(onAuthenticated).toHaveBeenCalledOnce());
});

it.each([
  [410, "TOKEN_EXPIRED", "", "Este link expirou"],
  [409, "TOKEN_ALREADY_USED", "", "Esta conta já foi ativada"],
  [400, "VALIDATION_ERROR", "dados inválidos", "Link inválido"],
  [400, "PASSWORD_POLICY", "mensagem da API", "Informe uma senha com pelo menos 6 caracteres, contendo letras e números"],
  [403, "COMPANY_NOT_ALLOWED", "", "Empresa indisponível"],
  [429, "", "", "Muitas tentativas"],
  [503, "", "", "Ativação indisponível"],
])("exibe e foca o erro HTTP %i (%s, %s)", async (status, code, message, title) => {
  const { completeActivation } = setup();
  completeActivation.mockRejectedValueOnce({ status, code, message });
  submit();
  const alert = await screen.findByRole("alert");
  expect(alert).toHaveTextContent(title);
  expect(alert).toHaveFocus();
});

it("orienta vincular grupo com empresa e permissão quando falta permissão", async () => {
  const { completeActivation } = setup();
  completeActivation.mockRejectedValueOnce({ status: 403, code: "NO_PERMISSION" });
  submit();
  const alert = await screen.findByRole("alert");
  expect(alert).toHaveTextContent("Sem permissão de acesso");
  expect(screen.getByText(/Sua senha foi definida/)).toBeVisible();
  expect(screen.getByText(/vincular um grupo com empresa e permissão/)).toBeVisible();
  expect(screen.getByText(/recuperação de senha/)).toBeVisible();
  expect(screen.queryByText(/reenviar o convite/)).toBeNull();
  expect(screen.queryByText(/Tente novamente em alguns minutos/)).toBeNull();
});
