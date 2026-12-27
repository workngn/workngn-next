import { html, icon } from "./ui.js";

// Keep operator setup separate from all personal state, including the route,
// drafts and account profile. This guide never starts a process or sends data.
export function setupLocalTeam(modal, drawer, handler) {
  const entry = document.querySelector("#team-entry");
  entry.hidden = false;
  entry.innerHTML = html`${icon("people")} Local team <span>Preview</span>`;

  function open() {
    if (document.querySelector("dialog[open]")) return;
    if (document.body.classList.contains("show-nav")) drawer(false);
    modal.innerHTML = html`<div class="team-intro">
      <div class="team-heading"><span>On this Mac · Preview</span>
        <button type="button" class="icon-button" aria-label="Close team setup" data-action="cancel">${icon("close")}</button>
      </div>
      <h2 id="dialog-title" tabindex="-1">Try a team workspace</h2>
      <p>Explore shared channels, private messages and a ticket board with two test accounts. Your personal workspace stays open. Nothing here is copied over.</p>
      <aside><strong>Use invented data only.</strong> The person running the server can approve any test account and read the database.</aside>
      <ol>
        <li><strong>Start the local server</strong><p>Use a trusted Workngn checkout with Go 1.27 and PostgreSQL 19. Keep the operator’s Terminal open.</p>
          <details><summary>First time on this Mac?</summary>
            <p>In the repository’s <code>hosted</code> folder, check <code>pg_config --bindir</code> points to trusted PostgreSQL tools. Then run these commands yourself.</p>
            <pre tabindex="0" aria-label="Temporary server commands">stage_dir=$(mktemp -d) &amp;&amp;
go build -o "$stage_dir/workngn-stage" ./cmd/workngn-stage &amp;&amp;
"$stage_dir/workngn-stage" -pg-bin "$(pg_config --bindir)"</pre>
            <p>This temporary server removes its database on exit. To keep test work across restarts, follow <code>hosted/LOCAL.md</code> instead.</p>
          </details>
        </li>
        <li><strong>Check this run’s address</strong><p>Use only the new HTTPS address and certificate fingerprint printed in your own Terminal. Never enter a password or a personal account.</p></li>
        <li><strong>Approve each sign-in</strong><p>Choose Sign in. Match the complete reference before approving an alias in Terminal. Use separate sessions for Alice and Bob.</p></li>
      </ol>
      <p class="team-help">Finish edits and type <code>quit</code> in the operator’s Terminal to stop the server.</p>
      <div class="team-footer"><button data-action="cancel" type="button">Stay personal</button>
        <button type="button" id="team-connect" class="primary">Open team window…</button></div>
      <p role="status" class="form-error" hidden></p>
    </div>`;
    const connect = modal.querySelector("#team-connect");
    const note = modal.querySelector(".form-error");
    if (!handler) {
      connect.disabled = true;
      note.textContent = "This build has no verified team connection. For the separate browser exercise, see hosted/STAGING.md.";
      note.hidden = false;
    }
    connect.onclick = async event => {
      if (!event.isTrusted || connect.disabled || !handler) return;
      connect.disabled = true;
      try {
        if (await handler.postMessage({ action: "open" }) === true && connect.isConnected) modal.close();
      } catch {
        note.textContent = "Couldn’t open team setup. Keep the personal window open and try again.";
        note.hidden = false;
      } finally {
        connect.disabled = false;
      }
    };
    modal.showModal();
    modal.querySelector("#dialog-title").focus();
  }

  entry.onclick = open;
  window.workngnTeamGuide = open;
}
