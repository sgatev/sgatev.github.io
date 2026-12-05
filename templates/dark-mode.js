// The initial theme is applied by an inline script in <head> to avoid a flash
// of the wrong theme. This file only wires up the toggle.
function toggleDarkMode() {
  const enabled = document.documentElement.classList.toggle("dark-mode");
  try {
    localStorage.setItem("darkModeEnabled", enabled ? "true" : "false");
  } catch (e) {}
}

document.getElementById("dark-mode-toggle").style.display = "block";
