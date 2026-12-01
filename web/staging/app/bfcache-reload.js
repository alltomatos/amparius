// Evita que o bfcache reexiba DOM/estado antigo após um novo deploy
// (hipótese líder para a tela antiga vista em hml após o PR #131):
// sem revalidação com o servidor, o navegador reexibe a página
// congelada em memória em vez de buscar o HTML/assets atuais.
window.addEventListener("pageshow", (event) => {
  if (event.persisted) {
    location.reload();
  }
});
