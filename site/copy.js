const copy = document.querySelector(".terminal button");
const commands = document.querySelector(".terminal code");
const feedback = document.querySelector('[role="status"]');

if (navigator.clipboard?.writeText) {
  copy.hidden = false;
  let reset;
  copy.onclick = async () => {
    clearTimeout(reset);
    try {
      await navigator.clipboard.writeText(commands.textContent);
      copy.textContent = feedback.textContent = "Copied";
    } catch {
      const range = document.createRange();
      range.selectNodeContents(commands);
      const selection = window.getSelection();
      selection.removeAllRanges();
      selection.addRange(range);
      copy.textContent = feedback.textContent = "Copy manually";
    }
    reset = setTimeout(() => {
      copy.textContent = "Copy commands";
      feedback.textContent = "";
    }, 3000);
  };
}
