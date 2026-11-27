const theme = document.getElementById("theme");
const systemTheme = matchMedia("(prefers-color-scheme: dark)");
const root = document.documentElement;

function darkMode() {
  return root.dataset.theme === "dark" || (!root.dataset.theme && systemTheme.matches);
}

function updateThemeButton() {
  theme.setAttribute("aria-pressed", String(darkMode()));
  theme.setAttribute("aria-label", darkMode() ? "Включить светлую тему" : "Включить тёмную тему");
}

updateThemeButton();
systemTheme.addEventListener("change", updateThemeButton);
theme.addEventListener("click", () => {
  root.dataset.theme = darkMode() ? "light" : "dark";
  try {
    localStorage.setItem("ut-theme", root.dataset.theme);
  } catch {
    // The theme still applies to the current page.
  }
  updateThemeButton();
  document.dispatchEvent(new Event("budget-theme"));
});

document.addEventListener("submit", (event) => {
  const message = event.target.dataset.confirm;
  if (message && !window.confirm(message)) event.preventDefault();
});
