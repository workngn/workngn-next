# Workngn Next local preview

Use only a build you made or trust. These test archives have no release signature or notarization. Keep your system protections enabled. You need Git, a browser and a disposable Git checkout with at least one commit. The demo runs without Go, provider tools or sign-in.

From the extracted folder, substitute absolute paths for your own checkout and a new private data folder outside it. Keep the data folder outside this installation as well.

```sh
./workngn-next -repo "/path/to/checkout" -data "/path/to/private-data"
```

Paste the printed loopback address into your browser. If the default port is busy, add `-listen 127.0.0.1:0` to use a free port. Use invented text on a trusted machine. Other local processes can access demo tickets.

Choose **Use example**, create a ticket and choose **Run demo**. Inspect the Markdown brief in the diff and accept the commit. In the checkout, `git branch --list 'workngn/*'` shows the local branch. Your current branch stays in place. Accepting does not merge or publish.

Press Ctrl+C to stop. Reuse both paths to resume. Before updating, stop the app and back up the checkout including Git history and the matching data folder together. Extract the verified replacement into a fresh folder, run it with the same paths and check your saved ticket. Keep the old installation and backups until you have verified the update.

The separate handoff and GitHub publishing commands are optional. Read `./workngn-handoff prepare -h` and `./workngn-publish -h` before using them. Publishing may send code and ticket text to GitHub.
