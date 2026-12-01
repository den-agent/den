/** The copy button of fenced code blocks. */
async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    return false;
  }
}

document.addEventListener("click", async (event) => {
  const target = event.target as Element;

  const codeButton = target.closest<HTMLElement>("[data-copy-code]");
  if (codeButton) {
    const code = codeButton.closest(".code-block")?.querySelector("pre code")?.textContent ?? "";
    if (await copyText(code)) {
      codeButton.classList.add("copied");
      setTimeout(() => codeButton.classList.remove("copied"), 1200);
    }
  }
});
