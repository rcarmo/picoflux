export default [{
  files: ["reeder.js"],
  languageOptions: { ecmaVersion: 2022, sourceType: "script", globals: {
    window:"readonly",document:"readonly",location:"readonly",history:"readonly",navigator:"readonly",fetch:"readonly",DOMParser:"readonly",URL:"readonly",URLSearchParams:"readonly",FormData:"readonly",CustomEvent:"readonly",AbortController:"readonly",requestAnimationFrame:"readonly",setTimeout:"readonly",clearTimeout:"readonly",sessionStorage:"readonly",localStorage:"readonly",matchMedia:"readonly",NodeFilter:"readonly",IntersectionObserver:"readonly",open:"readonly",innerHeight:"readonly",innerWidth:"readonly",console:"readonly"
  }},
  rules: { "no-undef": "error" }
}];
