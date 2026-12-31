// Saves a click: a new choice shows the list at once. Everything works without it.
for (const choice of document.querySelectorAll(".filters select")) {
  choice.addEventListener("change", () => choice.form.requestSubmit());
}
