// Saves clicks: a new choice is sent at once. Everything works without it.
for (const choice of document.querySelectorAll(".filters select, .category select")) {
  choice.addEventListener("change", () => choice.form.requestSubmit());
}
document.documentElement.classList.add("script"); // hides buttons that are not needed then

// After a change of a row, the same list is where it was. Only a number is stored.
const place = sessionStorage.getItem("place");
sessionStorage.removeItem("place");
if (place) scrollTo(0, Number(place));
for (const form of document.querySelectorAll("tbody form, .message")) {
  form.addEventListener("submit", () => sessionStorage.setItem("place", scrollY));
}
