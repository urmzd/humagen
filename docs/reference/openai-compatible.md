# OpenAI-compatible servers

Humagen reaches every model server that is not Anthropic or Google through
the OpenAI API. It has no adapter for a particular server product. A server
works with Humagen when it accepts the requests on this page.

## Set up a server

In the console, open **Settings → Model providers** and select **Add
OpenAI-Compatible Server**. Give it a name, the base URL and, when the
server checks one, a key. In a spec, write a model of kind `openai`:

```yaml
models:
  - name: local                       # what agents name as their provider
    kind: openai
    openai:
      base_url: "http://127.0.0.1:8000/v1"
      # key: {ref: env:LOCAL_MODEL_KEY}   # only when the server checks a key
```

`humagenctl setup` offers the same choice as **An OpenAI-compatible server**.

| Field | Rule |
|-------|------|
| `base_url` | The API root, with its `/v1`. An `http` or `https` URL with no user name or password in it. Humagen adds the path of each request to it |
| `key` | A reference, such as `{ref: env:NAME}`. Sent as `Authorization: Bearer <key>`. Leave it out for a server that checks no key |
| `max_output_tokens` | Optional. Sent as `max_completion_tokens` |
| `native_tools` | Not available. Kind `openai` cannot send native tools |

Kind `groq` is kind `openai` with Groq's base URL and `env:GROQ_API_KEY` filled in.

## Chat requests

Humagen sends each model call as `POST {base_url}/chat/completions`.

| Field | When Humagen sends it |
|-------|-----------------------|
| `model` | Always: the model id the agent names |
| `messages` | Always, with the roles `system`, `user`, `assistant` and `tool` |
| `stream: true` and `stream_options: {include_usage: true}` | On a streamed call. The answer comes back as server-sent events |
| `tools` | When the agent has tools. Each tool is a `function` with a JSON Schema for its parameters |
| `tool_choice` | When the call names a choice: `none`, `required` or one function |
| `response_format` of type `json_schema` | When the call asks for structured output |
| `max_completion_tokens` | When the model block sets `max_output_tokens` |
| `image_url` content parts | When a message carries an image |

Humagen sends only fields that the OpenAI API defines. Set a server's own
options, such as its context window, on the server.

Humagen uses the Responses API (`POST {base_url}/responses`) for one case
only: a model that its catalog lists as calling tools only through that API.
A model on your own server is not in that list, so it stays on Chat
Completions.

## What the server must support

1. Stream Chat Completions as server-sent events.
2. Stream tool calls as `tool_calls` deltas, each with its `index`, `id`, `function.name` and `function.arguments`. Every built-in agent has tools.
3. Accept `max_completion_tokens` when you set `max_output_tokens`.
4. Accept `response_format` of type `json_schema` for structured output.
5. Send a `usage` object in a chunk of the stream. Without it, Humagen counts no tokens for the call.

## Embeddings

A knowledge embedder of kind `openai` sends `POST {base_url}/embeddings`:

```yaml
knowledge:
  embedder:
    kind: openai
    openai: {base_url: "http://127.0.0.1:8000/v1", model: YOUR_EMBEDDING_MODEL, dimensions: 768}
```

| Part | What Humagen does |
|------|-------------------|
| Request body | `model`, `input` as a list of strings, and `encoding_format: "float"` |
| Batch | At most 64 texts in one request |
| Response | Reads `data`, each item with its `index` and its `embedding` |
| Width | Refuses a vector that is not `dimensions` floats wide |
| Failure | Does not retry. A failed batch writes nothing |
| Time limit | 60 seconds for one request |
| Key | Sent as `Authorization: Bearer <key>` when `key` is set |

Leave `base_url` out to use OpenAI's own API.
