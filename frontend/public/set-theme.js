// Applies the stored theme before the first paint. Mirrors resolveTheme in
// lib/theme.ts (lib/theme.test.ts keeps them in step).
(function () {
  try {
    var themes = [
      "homebox",
      "garden",
      "light",
      "cupcake",
      "bumblebee",
      "emerald",
      "corporate",
      "synthwave",
      "retro",
      "cyberpunk",
      "valentine",
      "halloween",
      "forest",
      "aqua",
      "lofi",
      "pastel",
      "fantasy",
      "wireframe",
      "black",
      "luxury",
      "dracula",
      "cmyk",
      "autumn",
      "business",
      "acid",
      "lemonade",
      "night",
      "coffee",
      "winter",
    ];
    var preferences = JSON.parse(localStorage.getItem("homebox/preferences/location"));
    if (!preferences || !preferences.theme) {
      return;
    }

    var theme = preferences.theme;
    var fallback = "homebox";
    if (theme === "system") {
      var dark = window.matchMedia("(prefers-color-scheme: dark)").matches;
      theme = dark ? preferences.systemDarkTheme : preferences.systemLightTheme;
      fallback = dark ? "night" : "homebox";
    }
    if (themes.indexOf(theme) === -1) {
      theme = fallback;
    }

    document.documentElement.setAttribute("data-theme", theme);
    document.documentElement.classList.add("theme-" + theme);
  } catch (e) {
    console.error("Failed to set theme", e);
  }
})();
