# Shift Lead recording

The film uses the released Humagen v0.342.0 (8f80c78b6) with its console.
It joins three Chrome captures of one local workspace. A script typed and clicked in the real UI, in the windows of two signed-in people.
We shortened pauses and held the answer on screen. This is a selected example, not a timing or reliability test.

## Setup

Use an isolated, loopback-only server with memory storage and the development identity provider.
It has two invented people, Mia (admin) and Leo (manager): `-auth=mock -mock-personas people.json`.

The replies come from Qwen3 8B in Ollama, on the same Mac.
A loopback proxy forwarded each request to Ollama unchanged, except that it turned the model's thinking mode off and set the temperature to 0.2.
We added the proxy as a compatible endpoint named `local` and declared streaming, tools and structured output for the model.
The built-in coordinator was installed, because a new agent takes its model from there. It answers nothing in this film.

## Repeat the example

1. Create a project named Morning shift.
2. Open New Agent, start from scratch, name it Shift Lead, select Inspector and create it.
3. In Settings, open Instructions. Save the following as revision 2.

> Turn shift notes into a checklist. Write one bullet for each open task: the owner in bold, the task, then the deadline. If nobody is assigned, write Unassigned. Skip completed work. Return only the checklist.

4. As Leo, start a shared session in Morning shift with Shift Lead selected to answer. Post "Morning handoff. Paste your notes here." without asking an agent.
   The film's session was started through the API: `POST /api/v1/sessions?view=thread` with `agents: ["shift-lead"]` and `post_only: true`.
5. As Mia, send these synthetic notes.

> Leo will count boxes by 2 pm. Nobody has claimed the noon freezer check. Mia will call the supplier by 10 am.

6. Check the reply against the notes. This take kept Leo and Mia and marked the noon freezer check unassigned.
7. As Leo, reply "@mia I’ll take the freezer check." As Mia, reply "@leo Thanks. That covers the morning." A message that tags only a person starts no agent.

In earlier trials the same model kept the freezer check unassigned after Leo claimed it, and wrote extra notes when it used a tool. Review results before acting.

The agent generated its reply. It used no tools and changed no assignments. Leo and Mia's messages are scripted.
The film does not demonstrate an approval, the coordinator or autonomous learning.
