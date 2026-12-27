// Both fields are omitted for uncapped sessions. Partial or malformed counts
// must never enable a request.
export function validCount({ requestLimit: limit, remainingRequests: left } = {}) {
  if (limit === undefined && left === undefined) return true;
  return Number.isInteger(limit) && limit > 0 && limit <= 9999 &&
    Number.isInteger(left) && left >= 0 && left <= limit;
}

export function remaining(value) {
  if (!validCount(value)) return "Count unavailable";
  if (!value?.requestLimit) return "";
  return value.remainingRequests + " of " + value.requestLimit + " remaining";
}

export function canRequest(value) {
  return validCount(value) && value?.remainingRequests !== 0;
}

export function matchesCount(codex, preview) {
  return canRequest(codex) && codex?.requestLimit === preview.requestLimit &&
    codex?.remainingRequests === preview.remainingRequests;
}

export function sessionNote(codex) {
  if (!codex?.unlocked || !remaining(codex)) return "";
  const guidance = canRequest(codex) ? "Sending a request clears earlier previews." :
    "New requests are unavailable. You can still review and accept saved results.";
  return "Session requests · " + remaining(codex) + ". " + guidance;
}

export const countHelp = "Sending this request uses one slot, even if you stop it later. The limit counts requests. Charges can vary.";
