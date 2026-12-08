// QugfqMz2: logout A → login B sem reload. O cache do seletor de empresa vive
// em memória (company-switch.js) e não pode levar empresas/tenant da sessão
// anterior para a sessão seguinte. O teste usa o controlador REAL do arquivo
// clássico carregado pela página (não um dublê do cache).
import { beforeEach, expect, it, vi } from "vitest";
import { cleanup, render, screen, waitFor } from "@testing-library/preact";
import userEvent from "@testing-library/user-event";
import "../../company-switch.js";
import { AuthenticatedApp } from "@/AuthenticatedApp";
import { resetQueryClientForTests } from "@/tenant/query";

beforeEach(resetQueryClientForTests);

const COMPANY_A = { id: "company-a", legalName: "Empresa A" };
const COMPANY_B = { id: "company-b", legalName: "Empresa B" };

function context(user, companies) {
  return {
    apiBase: "",
    fetchImpl: async (url) => {
      const path = String(url);
      if (path.includes("/v1/users/me/visible-modules")) {
        return { ok: true, status: 200, json: async () => ({ modules: [] }) };
      }
      if (path.includes("/v1/users/me/ui-preference")) {
        return { ok: true, status: 200, json: async () => ({ navMode: "top", locale: "pt-BR" }) };
      }
      return { ok: false, status: 404, json: async () => ({}) };
    },
    session: {
      getAccessToken: () => "token-" + user.id,
      currentUser: () => user,
      logout: vi.fn(async () => {}),
      switchCompany: vi.fn(async () => ({ user })),
    },
  };
}

function switcherFor(session, companies) {
  return window.AmpariusCompanySwitch.createCompanySwitch({
    session,
    clientAPI: { listCompanies: async () => ({ items: companies.current }) },
  });
}

it("logout A e login B na mesma aba não reutilizam as empresas de A", async () => {
  const user = userEvent.setup();
  const companies = { current: [COMPANY_A] };
  const ctxA = context({ id: "u-a", companyId: COMPANY_A.id, email: "a@example.test" }, companies);
  const switcher = switcherFor(ctxA.session, companies);
  ctxA.switcher = switcher;
  const onLoggedOut = vi.fn();

  render(<AuthenticatedApp ctx={ctxA} switcher={switcher} userEmail="a@example.test" onLoggedOut={onLoggedOut} />);
  const first = await screen.findByLabelText("Trocar de empresa");
  await waitFor(() => expect(first).toHaveValue(COMPANY_A.id));
  await screen.findByRole("option", { name: "Empresa A" });

  await user.click(screen.getByRole("button", { name: "Sair" }));
  await waitFor(() => expect(onLoggedOut).toHaveBeenCalled());
  expect(switcher.listCompanies()).toEqual([]);

  cleanup();
  companies.current = [COMPANY_B];
  const ctxB = context({ id: "u-b", companyId: COMPANY_B.id, email: "b@example.test" }, companies);
  ctxB.switcher = switcher;
  render(<AuthenticatedApp ctx={ctxB} switcher={switcher} userEmail="b@example.test" onLoggedOut={vi.fn()} />);

  const second = await screen.findByLabelText("Trocar de empresa");
  await waitFor(() => expect(second).toHaveValue(COMPANY_B.id));
  expect(screen.queryByRole("option", { name: "Empresa A" })).toBeNull();
  expect(screen.getByRole("option", { name: "Empresa B" })).toBeVisible();
  expect(switcher.listCompanies().map((company) => company.id)).toEqual([COMPANY_B.id]);
});
