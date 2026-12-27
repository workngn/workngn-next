"use strict";

function validSelection(paths) {
  return Array.isArray(paths) && paths.length >= 1 && paths.length <= 4 &&
    paths.every(path => typeof path === "string" && path.length <= 240 &&
      /^([a-zA-Z][a-zA-Z0-9_-]*\/)*[a-zA-Z][a-zA-Z0-9_-]*(\.[a-zA-Z0-9_-]+)*\.(go|js|ts|tsx|css)$/.test(path)) &&
    new Set(paths.map(path => path.toLowerCase())).size === paths.length;
}

function coordinatedPaths(ticket) {
  const files = ticket.files;
  const oid = value => typeof value === "string" && /^(?:[0-9a-f]{40}|[0-9a-f]{64})$/.test(value);
  if (!ticket.edit || !Array.isArray(files) || files.length < 2 || files.length > 4 ||
      !oid(ticket.base) || ticket.path !== undefined || ticket.blob !== undefined ||
      ticket.previousBlob !== undefined) return null;
  const validBlob = blob => oid(blob) && blob.length === ticket.base.length;
  if (ticket.revisionOf && !validBlob(ticket.previousCommit)) return null;
  if (!files.every(f => f && validBlob(f.blob) &&
      (ticket.revisionOf ? validBlob(f.previousBlob) : f.previousBlob === undefined))) return null;
  const paths = files.map(f => f.path);
  return validSelection(paths) ? paths : null;
}

// Workngn's verified patch uses fixed a/ and b/ prefixes and simple
// repository paths. A selected file can be unchanged in the final commit.
function changedFiles(paths, patch) {
  if (!paths || !patch?.startsWith("diff --git ")) return null;
  const changed = new Set();
  for (const line of patch.split("\n")) {
    if (!line.startsWith("diff --git ")) continue;
    const path = paths.find(p => line === "diff --git a/" + p + " b/" + p);
    if (!path || changed.has(path)) return null;
    changed.add(path);
  }
  return changed;
}

// Rebuild the exact Go JSON wire form, including nested files. Parsing
// alone would silently discard duplicate keys or ignore extra fields.
function matchingRequest(ticket, preview) {
  const expected = { TicketID: ticket.id, Title: ticket.title, Description: ticket.description };
  const base = ticket.revisionOf ? ticket.previousCommit : ticket.base;
  if (ticket.edit && preview.base !== ticket.base) return false;
  if (ticket.files !== undefined) {
    const paths = coordinatedPaths(ticket);
    const sources = preview.sources;
    if (!paths || preview.source !== undefined || !Array.isArray(sources) || sources.length !== paths.length) return false;
    const encoder = new TextEncoder();
    let size = 0;
    expected.Base = base;
    expected.Files = [];
    for (const [i, path] of paths.entries()) {
      const source = sources[i], file = ticket.files[i];
      const blob = ticket.revisionOf ? file.previousBlob : file.blob;
      if (!source || source.path !== path || source.base !== base || source.blob !== blob ||
          typeof source.content !== "string" || !source.content.trim()) return false;
      size += encoder.encode(source.content).length;
      if (size > 32768) return false;
      expected.Files.push({ Path: path, Blob: blob, Content: source.content });
    }
  } else if (preview.sources !== undefined) {
    return false;
  } else if (ticket.edit) {
    const file = preview.source;
    if (!ticket.path || !ticket.base || !ticket.blob || !file || file.path !== ticket.path ||
        file.base !== base || file.blob !== (ticket.revisionOf ? ticket.previousBlob : ticket.blob) ||
        typeof file.content !== "string" || !file.content) return false;
    Object.assign(expected, { Path: ticket.path, Base: file.base, Blob: file.blob, Content: file.content });
  } else if (preview.source || ticket.path || ticket.revisionOf) {
    return false;
  }
  if (ticket.revisionOf) {
    if (!ticket.feedback || !ticket.previousCommit || (!ticket.files && !ticket.previousBlob)) return false;
    Object.assign(expected, { RevisionOf: ticket.revisionOf, Feedback: ticket.feedback });
  }
  const wire = JSON.stringify(expected).replace(/[<>&\u2028\u2029]/g, char =>
    "\\u" + char.charCodeAt(0).toString(16).padStart(4, "0"));
  return preview.prompt === wire;
}
