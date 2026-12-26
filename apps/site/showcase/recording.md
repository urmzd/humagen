# The film: 17 checks passed. One hid a bug.

The film tells what happened on [pull request 713](https://github.com/urmzd/humagen/pull/713) on December 4, 2026.
It is drawn by code from the public record. Nothing in it is invented.

## Where each line comes from

| In the film | Source |
|---|---|
| 17 checks passed, and their names | The check runs on commit `80aaa052`: 17 succeeded and 2 deploy jobs were skipped |
| "This check validates 162 Slack layouts." | The Slack Block Kit job on commit `37556050`, after the fix, printed 162 `ok` lines from `cli validate` |
| "No projects matched the filters" | The same job on commit `80aaa052`, with the bug. `cli validate` checked nothing, and the job succeeded |
| `package.json`, line 14 | `git show 80aaa052:package.json` |
| "No package has that name." | `apps/slacksandbox` was named `@humagen/slacksandbox` |
| "@humagen review please" | The [comment](https://github.com/urmzd/humagen/pull/713#issuecomment-7399443261) that asked |
| 2:39, from the request to the review | The request was posted at 02:52:47 UTC. Humagen's answer had its last edit at 02:55:26 UTC (`lastEditedAt` in GitHub's GraphQL API) |
| The review | Humagen's [answer](https://github.com/urmzd/humagen/pull/713#issuecomment-7399445243). See below |
| The one-line fix | `git diff 80aaa052 37556050 -- package.json` |
| "Then it merged." | Humagen [checked the fix](https://github.com/urmzd/humagen/pull/713#issuecomment-7400183033) and approved. The pull request merged on December 4 |

The other tests in the Slack Block Kit job did run on both commits. Only its layout validation was empty.
Job logs expire on GitHub after a while, so keep these numbers when the logs are gone.

## The review card

On December 4 Humagen wrote its review as a comment. Today a review is a card in the console.
[replay-review.mjs](film/replay-review.mjs) is a local model that repeats the first three findings of that comment, in its words, with short titles added.
The card in the film and on the page is the current console showing that replay. The page says so.

1. Build the console, and build `scripts/screens/fixture-host`. Its GitHub is in memory.
2. Run `node film/replay-review.mjs`. It listens on 127.0.0.1:8097.
3. Start the fixture with `-auth=mock`, memory stores and a compatible model server at that address.
4. Create an agent named `github-reviewer` with the `submit_review` tool. Start a session with it selected, and ask it to review the pull request.
5. Capture the card up to its first finding, in both themes, at widths of 390 and 820 CSS pixels and 3x density. Copy the dark one at 820 wide and 2x density, with the page around it, to `film/review.png`.

## Draw the film again

```sh
node apps/site/showcase/film/render.mjs
```

It needs Chrome and ffmpeg. It writes `public/demo/review.mp4` and its poster. Open `film/film.html` from a server at the repository root to watch it live.
