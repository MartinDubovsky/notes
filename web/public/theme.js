// Runs before the first paint, so the page never flashes in the wrong theme.
;(function () {
  var dark = matchMedia('(prefers-color-scheme: dark)')
  window.applyTheme = function () {
    var want = localStorage.getItem('theme')
    var theme = want === 'light' || want === 'dark' ? want : dark.matches ? 'dark' : 'light'
    document.documentElement.dataset.theme = theme
    document.querySelector('meta[name=theme-color]').content = theme === 'dark' ? '#11141d' : '#e9edf4'
  }
  dark.addEventListener('change', window.applyTheme)
  window.applyTheme()
})()
