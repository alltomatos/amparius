// Ícones SVG outline dos módulos, paleta da logo (#00274C / #0073CF, §10.2
// do desenho CW). Monocromáticos (currentColor); o estado ativo é resolvido
// via CSS (cor + preenchimento), não por um segundo conjunto de arquivos.
import { h } from "preact";

function svg(paths, viewBox = "0 0 24 24") {
  return (props) =>
    h(
      "svg",
      {
        viewBox,
        width: props.size || 22,
        height: props.size || 22,
        fill: "none",
        stroke: "currentColor",
        "stroke-width": "1.6",
        "stroke-linecap": "round",
        "stroke-linejoin": "round",
        "aria-hidden": "true",
        class: props.class,
      },
      paths.map((d) => h("path", { d })),
    );
}

// financeiro: carteira
export const IconFinanceiro = svg([
  "M3 7.5h18v10.5a1.5 1.5 0 0 1-1.5 1.5h-15A1.5 1.5 0 0 1 3 18V7.5Z",
  "M3 7.5 5.6 4.8A2 2 0 0 1 7 4.2h10a2 2 0 0 1 1.4.6L21 7.5",
  "M15 12.5h3",
]);

// funerário: flor/coroa estilizada (pétalas simples, sem símbolo religioso)
export const IconFunerario = svg([
  "M12 3c1.6 1.4 2.4 2.9 2.4 4.4A2.4 2.4 0 0 1 12 9.8 2.4 2.4 0 0 1 9.6 7.4C9.6 5.9 10.4 4.4 12 3Z",
  "M5.2 8.4c2 0 3.6 1 4.5 2.4a2.4 2.4 0 0 1-1.1 3.5 2.4 2.4 0 0 1-3-1C4.8 11.7 4.6 10 5.2 8.4Z",
  "M18.8 8.4c-2 0-3.6 1-4.5 2.4a2.4 2.4 0 0 0 1.1 3.5 2.4 2.4 0 0 0 3-1c0.8-1.6 1-3.3.4-4.9Z",
  "M12 9.8V21",
  "M8 21h8",
]);

// cadastros: ficha/pessoa
export const IconCadastros = svg([
  "M6 3.5h9.5L19 7v13.5a0.5 0.5 0 0 1-.5.5H6a0.5.5 0 0 1-.5-.5V4a0.5.5 0 0 1 .5-.5Z",
  "M9 12.2a2 2 0 1 0 0-4 2 2 0 0 0 0 4Z",
  "M6.6 17.2c.5-1.8 1.9-2.8 3.8-2.8s3.3 1 3.8 2.8",
]);

// estoque: caixa
export const IconEstoque = svg([
  "M3.5 8 12 4l8.5 4-8.5 4-8.5-4Z",
  "M3.5 8v8.5L12 20.5l8.5-4V8",
  "M12 12v8.5",
]);

// vendas: carrinho
export const IconVendas = svg([
  "M3.5 4.5h2l2 11h10l1.8-7.5H6.4",
  "M8.5 19.5a1 1 0 1 0 0-2 1 1 0 0 0 0 2Z",
  "M15.5 19.5a1 1 0 1 0 0-2 1 1 0 0 0 0 2Z",
]);

// configurações: engrenagem
export const IconConfiguracoes = svg([
  "M12 15.2a3.2 3.2 0 1 0 0-6.4 3.2 3.2 0 0 0 0 6.4Z",
  "M19.4 13.6l1.2 1-1 1.7-1.5-.4a6.8 6.8 0 0 1-1.2.7l-.3 1.5h-2l-.3-1.5a6.8 6.8 0 0 1-1.2-.7l-1.5.4-1-1.7 1.2-1a6.9 6.9 0 0 1 0-1.4l-1.2-1 1-1.7 1.5.4c.36-.29.77-.53 1.2-.7l.3-1.5h2l.3 1.5c.43.17.84.41 1.2.7l1.5-.4 1 1.7-1.2 1c.07.46.07.93 0 1.4Z",
]);

export const MODULE_ICONS = {
  financeiro: IconFinanceiro,
  funerario: IconFunerario,
  cadastros: IconCadastros,
  estoque: IconEstoque,
  vendas: IconVendas,
  configuracoes: IconConfiguracoes,
};
