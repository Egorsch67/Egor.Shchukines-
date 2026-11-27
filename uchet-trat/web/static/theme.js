try {
  const savedTheme = localStorage.getItem("ut-theme");
  if (savedTheme === "light" || savedTheme === "dark") {
    document.documentElement.dataset.theme = savedTheme;
  }
} catch {
  // The system preference remains available when storage is disabled.
}
