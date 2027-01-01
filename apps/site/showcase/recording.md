# Where the pictures on the home page come from

The home page shows Humagen v0.342.0. Its pictures are of three kinds.

| Picture | What is real | What is an example |
|---|---|---|
| Three questions and their answers | The console, the agents that start, and what each one shows as it works | The questions and the words of the answers. They come from a script, not from a model |
| Make an agent, and Choose what needs a yes | The console and its action policy | The agent named Engineer and its task |
| The review of pull request 713 | The findings, the numbers and the pull request | The card, which shows the review again in the current version |

The film has its own list: [film credits](film-credits.md).

## The three questions

[answers/model.mjs](answers/model.mjs) is a small server that speaks Anthropic's Messages format and gives each agent its line.
[answers/humagen.yaml](answers/humagen.yaml) declares the agents. Nothing reaches a model provider.

1. Start `node model.mjs`. It listens on 127.0.0.1:8093.
2. Start `humagenctl start -open=false -f humagen.yaml` with no model keys in its environment. A key there would answer in place of the script.
3. Add the script as the model provider:

   ```sh
   curl -X PUT http://127.0.0.1:8092/api/v1/model-providers/anthropic \
     -H 'content-type: application/json' \
     -d '{"kind":"anthropic","base_url":"http://127.0.0.1:8093","model":"claude-sonnet-5-5"}'
   ```

4. Run `node record.mjs signups`, then `renewal`, then `library`. Each run records dark and light, at 1000 and 390 CSS pixels.
5. Run `python3 encode.py apps/site` from the repository root. It writes the clips to `public/demo` and the last picture of each to `src/assets/demo`.

The clips run 1.7 times as fast as the recording. The page says that they are faster and that the data is an example.

## The two other product pictures

1. Run `node agent.mjs` for the New Agent card.
2. Set the action policy so that writing a file needs a person: `PUT /api/v1/action-policy` with `{"rules":{"write_files":"ask"},"version":0}`.
3. Run `node approval.mjs`, and crop the pictures to the conversation.

## Pull request 713: the bug that 17 checks missed

[Pull request 713](https://github.com/urmzd/humagen/pull/713) is from December 4, 2026. Nothing in this part is invented.

| On the page | Source |
|---|---|
| 17 checks passed | The check runs on commit `80aaa052`: 17 succeeded and 2 deploy jobs were skipped |
| One of them had checked nothing | The Slack Block Kit job on that commit printed "No projects matched the filters" and succeeded. After the fix, on commit `37556050`, `cli validate` printed 162 `ok` lines |
| `package.json`, line 14 | `git show 80aaa052:package.json`. `apps/slacksandbox` was named `@humagen/slacksandbox` |
| 2 minutes and 39 seconds | The [request](https://github.com/urmzd/humagen/pull/713#issuecomment-7399443261) was posted at 02:52:47 UTC. Humagen's [answer](https://github.com/urmzd/humagen/pull/713#issuecomment-7399445243) had its last edit at 02:55:26 UTC (`lastEditedAt` in GitHub's GraphQL API) |
| One line fixed it | `git diff 80aaa052 37556050 -- package.json` |

The other tests in the Slack Block Kit job did run on both commits. Only its layout validation was empty.
Job logs expire on GitHub after a while, so keep these numbers when the logs are gone.

### The review card

On December 4 Humagen wrote its review as a comment. Today a review is a card in the console.
[replay-review.mjs](replay-review.mjs) is a local model that repeats the first three findings of that comment, in its words, with short titles added.

1. Build the console, and build `scripts/screens/fixture-host`. Its GitHub is in memory.
2. Run `node replay-review.mjs`. It listens on 127.0.0.1:8097.
3. Start the fixture with `-auth=mock`, memory stores and a compatible model server at that address.
4. Create an agent named `github-reviewer` with the `submit_review` tool. Start a session with it selected, and ask it to review the pull request.
5. Capture the card up to its first finding, in both themes, at widths of 390 and 820 CSS pixels and 3x density.
