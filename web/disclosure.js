"use strict";

// The preview displays ticket fields and source as plain text. Fail closed if
// the server would submit different text or additional fields to the model.
function matchingRequest(ticket, preview) {
  const file = preview.source;
  const expected = { TicketID: ticket.id, Title: ticket.title, Description: ticket.description };
  if (ticket.edit) {
    if (!ticket.path || !ticket.base || !ticket.blob || !file ||
        file.path !== ticket.path || file.base !== ticket.base || file.blob !== ticket.blob ||
        preview.base !== ticket.base || typeof file.content !== "string" || !file.content) return false;
    Object.assign(expected, { Path: ticket.path, Base: ticket.base, Blob: ticket.blob, Content: file.content });
  } else if (file || ticket.path) {
    return false;
  }
  try {
    const actual = JSON.parse(preview.prompt);
    if (!actual || Object.keys(expected).some(key => actual[key] !== expected[key])) return false;
    // Go's JSON encoder escapes these characters. Compare the wire form too,
    // since parsing alone silently discards duplicate object keys.
    const wire = JSON.stringify(expected).replace(/[<>&\u2028\u2029]/g, char =>
      "\\u" + char.charCodeAt(0).toString(16).padStart(4, "0"));
    return preview.prompt === wire;
  } catch {
    return false;
  }
}
