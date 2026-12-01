// Entrada de MEDIÇÃO do fluxo de login (ADR 0052, decisão 7).
//
// Não é uma página publicada nesta fatia: o build usa estas entradas para
// medir o gzip de cada fluxo com as telas ATUAIS (o app ainda é uma SPA de
// entrada única). Quando o rebuild separar login/home/financeiro de verdade,
// esta entrada vira a entrada de produção do fluxo. Só reexports de telas
// existentes — nenhuma tela é reescrita aqui.
export { Login } from "../Login.jsx";
