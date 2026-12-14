(() => {
  "use strict";

  const copyButton = document.querySelector("[data-copy-hash]");
  const hashElement = document.getElementById("setup-sha256");
  const status = document.querySelector("[data-copy-status]");

  if (!copyButton || !hashElement) {
    return;
  }

  copyButton.hidden = false;

  const originalLabel = copyButton.textContent;
  let resetTimer = 0;

  const showResult = (label, message) => {
    window.clearTimeout(resetTimer);
    copyButton.textContent = label;
    if (status) {
      status.textContent = message;
    }
    resetTimer = window.setTimeout(() => {
      copyButton.textContent = originalLabel;
    }, 2200);
  };

  const fallbackCopy = (value) => {
    const scratch = document.createElement("textarea");
    scratch.value = value;
    scratch.setAttribute("readonly", "");
    scratch.className = "clipboard-scratch";
    document.body.appendChild(scratch);
    scratch.select();
    let copied = false;
    try {
      copied = document.execCommand("copy");
    } catch (error) {
      copied = false;
    }
    scratch.remove();
    return copied;
  };

  copyButton.addEventListener("click", async () => {
    const value = hashElement.textContent.trim();
    let copied = false;

    if (navigator.clipboard && window.isSecureContext) {
      try {
        await navigator.clipboard.writeText(value);
        copied = true;
      } catch (error) {
        copied = false;
      }
    }

    if (!copied) {
      copied = fallbackCopy(value);
    }

    if (copied) {
      showResult("Kopyalandı", "SHA-256 değeri kopyalandı.");
    } else {
      showResult("Kopyalanamadı", "SHA-256 değeri kopyalanamadı. Metni elle seçip kopyalayın.");
    }
  });
})();
