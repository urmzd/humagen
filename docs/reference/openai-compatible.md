# OpenAI-compatible servers

Humagen reaches a model server through the OpenAI, Anthropic or Google API.
Most servers of open models speak the OpenAI API, which this page describes.
For the other two, see [Anthropic and Google formats](#anthropic-and-google-formats). It has no adapter for a particular server product. A server
works with Humagen when it accepts the requests on this page.

## Set up a server

In the console, choose **Compatible endpoint** in Get Started, or open **Settings →
Model providers** and select **Add Compatible Endpoint**:

1. Pick the server, such as Ollama, LM Studio, vLLM, LiteLLM, OpenRouter,
   Together AI or Groq. For any other, pick **Another server**.
2. Pick the API format and check the base URL. It is the address as the
   Humagen server reaches it. In a container, `localhost` is the container.
3. Give a key if the server checks one.
4. Select **Find Models** and pick the model that Humagen's own agents answer
   with, or type its name.

In a `Platform` document, put the following
under `spec`:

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
| `max_output_tokens` | Optional. Sent as `max_completion_tokens` for Chat Completions or `max_output_tokens` for Responses |
| `native_tools` | Not available. Kind `openai` cannot send native tools |

Kind `groq` is kind `openai` with Groq's base URL and `env:GROQ_API_KEY` filled in.

## Anthropic and Google formats

| Format | Kind | Base URL | Requests | Key |
|--------|------|----------|----------|-----|
| OpenAI | `openai` | The API root, with its `/v1` | `/chat/completions`, `/responses`, `/models` | `Authorization: Bearer` |
| Anthropic | `anthropic` | The root, without `/v1` | `/v1/messages`, `/v1/models` | `X-Api-Key` |
| Google | `google` | The root, without `/v1beta` | `/v1beta/models/{model}:streamGenerateContent`, `/v1beta/models` | `X-Goog-Api-Key` |

The console corrects a base URL that ends in one of those paths. A server that
checks no key gets none, and Humagen never sends it a vendor key found in its
own environment. The Anthropic and Google formats without a key are for
providers set up in the console. In a `Platform` document, kind `anthropic`
takes a `base_url` with its `key`, and kind `google` takes no `base_url`.

## Which endpoint receives a call?

Humagen looks up the model ID in its OpenAI catalog even when you set a
custom `base_url`. A proxy that serves a catalog model must support the
endpoint and options for that model.

- If the catalog says the model can call tools only through the Responses
  API, Humagen sends every call to `POST {base_url}/responses`. For example,
  `gpt-6.2-sol` uses this endpoint.
- All other model IDs use `POST {base_url}/chat/completions`. This includes
  `gpt-5.1` and IDs outside the catalog.

For a model ID outside the catalog, Humagen asks for structured output
through a tool named `final_answer` and omits `response_format`. If your
server supports only Chat Completions, give its models IDs that use that
endpoint.

Health and the console's **Check** button send `GET {base_url}/models`. A
status under 400 counts as up. A 401 or 403 means the server refused the key.

## Chat Completions requests

| Field | When Humagen sends it |
|-------|-----------------------|
| `model` | Always: the model id the agent names |
| `messages` | Always, with the roles `system`, `user`, `assistant` and `tool` |
| `stream: true` and `stream_options: {include_usage: true}` | On a streamed call. The answer comes back as server-sent events |
| `tools` | When the agent has tools. Each tool is a `function` with a JSON Schema for its parameters |
| `tool_choice` | When the call names a choice: `none`, `required` or one function |
| `max_completion_tokens` | When the model block sets `max_output_tokens` |
| `image_url` content parts | When a message carries an image |

Humagen sends only fields that the OpenAI API defines. Set a server's own
options, such as its context window, on the server.

## What a Chat Completions server must support

1. Stream Chat Completions as server-sent events.
2. Stream each tool call in `tool_calls` deltas. Send its `id` and `function.name` once, in its first delta. Send the same `index` and the next piece of `function.arguments` in each later delta. Every built-in agent has tools.
3. Stream each tool call whole before the next one starts, and send no `content` while a call is open. Humagen closes a call when a new call's `id` or any text arrives.
4. End each choice with a `finish_reason` before the stream closes. Humagen fails a stream without one as incomplete, even when all its text arrived.
5. Accept `max_completion_tokens` when you set `max_output_tokens`.
6. Send a `usage` object in a chunk of the stream. Without it, Humagen counts no tokens for the call.
7. Answer `GET {base_url}/models` with a status under 400, so that Health shows the server as up.

## Embeddings

A knowledge embedder of kind `openai` sends `POST {base_url}/embeddings`.
In a `System` document, put the following under `spec`:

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
