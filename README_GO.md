# 漳小橙AI问答平台 · Go edition

## 1.2.0 品牌与模型能力自动识别

The displayed product name is **漳小橙 AI 问答平台**. The internal executable, systemd service name, SQLite database path and `PINGTAI_*` environment-variable prefix intentionally remain unchanged so existing installations and upgrade scripts continue to work.

Model discovery now combines explicit metadata with provider-specific model catalogs:

- **SiliconFlow**: queries `/models?sub_type=chat` and `/models?type=image` to classify chat and image-generation models.
- **OpenRouter**: queries `/models?output_modalities=all` and the dedicated `/images/models` catalog. Endpoint metadata distinguishes the Chat Completions route from the dedicated Images API.
- **Other OpenAI-compatible providers**: reads available task, type, output-modality, capability and endpoint metadata. When only model IDs are exposed, known image-model families use conservative name rules; remaining IDs keep a clearly labelled chat-compatible fallback.

The provider model list displays the detection source. Explicit administrator changes are saved as manual overrides and preserved when models are rediscovered. Embedding/reranking and other non-chat/non-image tasks are marked **待确认** rather than being incorrectly offered for chat or image generation.

OpenRouter image models use its documented `POST /api/v1/images` route. Other OpenAI Images-compatible providers continue to use `POST /images/generations`.

## Release package

The editable frontend source is a Vue 3 application in frontend/. The built HTML, JavaScript, CSS and images are embedded into both Go executables with the Go embed feature. The release does not need Node.js or a separate web server at runtime. Building from source requires Node.js 20.19 or newer and npm.

The original circular red logo remains at `frontend/public/logo.png`. The `predev` and `prebuild` lifecycle scripts run `scripts/make-transparent-logo.mjs` to remove only the exterior white background, preserve enclosed white details in the seal, and generate `frontend/public/logo-transparent.png` with a real PNG alpha channel. The centered login mark, chat/welcome marks and browser favicon all use this transparent asset. The generator uses Node.js built-ins only and adds no dependency.

On Windows, run `build.ps1`. On Ubuntu/Linux, run `./build-linux.sh`. Both scripts build the Vue frontend, embed it in the Go executable, run Go tests and vet, and create a Linux release package. The Windows build also creates the Windows executable.

1. Installs frontend dependencies and runs the Vite production build in frontend/.
2. Copies frontend/dist/ into the Go embed source at internal/httpapi/web/.
3. Runs gofmt, go test ./... and go vet ./....
4. Builds the Windows AMD64 and Linux AMD64 executables.
5. Packages runtime configuration, startup scripts and deployment files.
6. Creates dist/pingtai-release.zip.

The ZIP contains:

- pingtai.exe: Windows AMD64 server, frontend embedded.
- pingtai-linux-amd64: Linux AMD64 server, frontend embedded.
- .env.example: safe configuration template, no secrets.
- start.bat: Windows launcher that opens the browser for platform login.
- manage-go.sh: Linux launcher.
- README.md: deployment instructions.
- deploy/: systemd and Nginx examples.

The ZIP intentionally excludes any local .env file and the original frontend folder. The HTML, JS, CSS, images and other static files are inside the executable.

## Windows deployment

1. Extract pingtai-release.zip to a writable directory.
2. Double-click start.bat. The platform starts and opens the normal login page.
3. On the first visit, create the first administrator account. The first account in a new SQLite database is automatically assigned the administrator role.
4. Sign in, open **平台管理 → 模型供应商**, add an OpenAI-compatible provider, enter its Base URL and API Key, discover models, select a default model, and activate the provider. The same management area also contains **知识库管理** and **登录设置**.
5. Restart the service after activating or changing the active provider. Then start a new conversation and begin using the platform.

There is no separate setup wizard, setup token, or first-run configuration page. SQLite is created automatically. The administrator manages providers, knowledge bases, the file center, login methods and local accounts inside the platform. The listening address and database path can be supplied through environment variables when needed; no MySQL server is required.

The console window is for service logs and shutdown. The EXE serves the embedded frontend directly; no frontend/ folder or separate web server is required.

## Linux deployment

To build from source on Ubuntu 22.04/24.04, install Go 1.26+, Node.js 20.19+, npm and (for PDF knowledge uploads) poppler-utils, then run `chmod +x build-linux.sh && ./build-linux.sh`. The script produces `dist/pingtai-linux-amd64` and, when `zip` is installed, `dist/pingtai-linux-amd64-release.zip`.

Extract the ZIP on a Linux AMD64 host, then run:

       chmod +x pingtai-linux-amd64 manage-go.sh
       ./manage-go.sh start

Open the platform address printed in the service log (default `http://127.0.0.1:5050`). On the first visit, create the first administrator account. No setup key, configuration link, or service restart is needed for initial account creation. After signing in, configure the model provider in **平台管理 → 模型供应商**. You can also create knowledge bases and choose local-account or school SSO login in the same management area. Restart the service after activating or changing the active model provider.

For systemd, use deploy/pingtai.service. The example uses systemd `StateDirectory=pingtai` to create `/var/lib/pingtai` with ownership for the service user; the SQLite database is stored at `/var/lib/pingtai/pingtai.db`. Use `systemctl restart pingtai` after activating or changing the active model provider.

## Ubuntu/Linux 版本升级指南（1.1.6 起）

本节适用于 Ubuntu/Linux 部署。升级包只替换程序，不包含 SQLite 数据库、知识文件原件或你的私有环境配置。**不要删除旧数据目录，也不要用空数据库覆盖旧数据库。**

### 1. 确认程序和数据库路径

先查看当前 systemd 服务实际使用的目录和数据库路径：

```bash
sudo systemctl cat pingtai
```

示例服务文件使用 `WorkingDirectory=/opt/pingtai` 和 `PINGTAI_DB_PATH=/var/lib/pingtai/pingtai.db`。如果你修改过安装目录或数据库位置，下面的 `APP_DIR`、`DB_PATH` 必须改成当前实际值；不要直接照抄示例路径。数据库旁边的 `files/` 目录也需要一起保留，它保存知识文件中心的原始文件。

### 2. 停止服务并备份

先停止服务，再复制 SQLite 数据库，避免运行中的 WAL 数据库只复制主文件而遗漏尚未检查点的数据。备份还应包含数据库同级的 `files/` 目录、当前程序、配置文件和环境文件：

```bash
APP_DIR=/opt/pingtai
DB_PATH=/var/lib/pingtai/pingtai.db
DB_DIR="$(dirname "$DB_PATH")"
BACKUP_DIR="/var/backups/pingtai/$(date +%F-%H%M%S)"

sudo systemctl stop pingtai
sudo install -d -m 700 "$BACKUP_DIR"
sudo cp -a "$DB_PATH" "$BACKUP_DIR/pingtai.db"
for suffix in -wal -shm; do
  if sudo test -f "${DB_PATH}${suffix}"; then
    sudo cp -a "${DB_PATH}${suffix}" "$BACKUP_DIR/"
  fi
done
if sudo test -d "$DB_DIR/files"; then
  sudo cp -a "$DB_DIR/files" "$BACKUP_DIR/files"
fi
sudo cp -a "$APP_DIR/pingtai-linux-amd64" "$BACKUP_DIR/"
if sudo test -f "$APP_DIR/pingtai-config.json"; then
  sudo cp -a "$APP_DIR/pingtai-config.json" "$BACKUP_DIR/"
fi
if sudo test -f /etc/pingtai.env; then
  sudo cp -a /etc/pingtai.env "$BACKUP_DIR/"
fi
sudo systemctl cat pingtai | sudo tee "$BACKUP_DIR/pingtai.service.txt" >/dev/null
echo "Backup saved to: $BACKUP_DIR"
```

请确认命令最后输出的备份目录存在，并且数据库和 `files/` 均已备份成功，再继续替换程序。

### 3. 解压新版本并启动

先把新的 `pingtai-linux-amd64-release.zip` 上传到服务器。以下假设压缩包位于 `/tmp/`：

```bash
APP_DIR=/opt/pingtai
RELEASE_ZIP=/tmp/pingtai-linux-amd64-release.zip
sudo unzip -o "$RELEASE_ZIP" -d "$APP_DIR"
sudo chmod 755 "$APP_DIR/pingtai-linux-amd64" "$APP_DIR/manage-go.sh"
sudo systemctl start pingtai
```

如果你同时修改了 systemd 单元文件，才需要执行 `sudo systemctl daemon-reload`；仅替换程序文件不需要重载单元。不要用发布包里的示例配置覆盖你已经定制的 `/etc/pingtai.env` 或 `/etc/systemd/system/pingtai.service`。

### 4. 验证升级结果

```bash
sudo systemctl status pingtai --no-pager
sudo journalctl -u pingtai -n 100 --no-pager
```

确认服务正常运行，并在浏览器中登录检查：历史对话是否显示、知识库是否存在、知识文件能否搜索和下载、模型渠道是否仍然配置。也可以访问 `http://服务器地址:5050/api/health` 检查服务和数据库健康状态。

### 5. 数据仍未显示或需要回滚

- 1.1.5 起，启动时会检查配置路径、保存路径、系统数据目录、systemd 数据目录和可识别的旧版本目录，并优先选择有效平台数据较完整的 SQLite 数据库。若旧数据库位于这些位置之外，请将 `PINGTAI_DB_PATH` 明确设置为旧数据库的绝对路径后再重启服务。
- 如果本地账户和学校 SSO 使用了不同的登录身份，即使用户名相同，历史记录也不会自动合并。请先尝试原来的登录方式；不要为了显示记录而直接修改数据库中的用户关联。
- 如需回退程序，先停止服务，再把备份目录中的 `pingtai-linux-amd64` 复制回 `APP_DIR`，然后重新启动服务。
- 只有确认数据库本身需要回退时，才在停止服务后恢复备份的数据库；数据库与同级 `files/` 目录应作为一组恢复。恢复旧备份会丢弃备份时间之后产生的新数据。

如果不是通过 systemd 启动，而是直接运行 `./manage-go.sh start`，升级前先在运行窗口按 `Ctrl+C` 停止进程；备份实际的 `PINGTAI_DB_PATH`（默认通常为 `$XDG_DATA_HOME/pingtai/pingtai.db` 或 `~/.local/share/pingtai/pingtai.db`）、数据库同级 `files/` 目录及配置文件，再替换程序并重新运行启动脚本。手动部署请使用原来的运行账户，避免因切换 Linux 用户而读取到另一份用户数据目录。

## Platform initialization and data

- The first visit checks whether the SQLite database contains any account. If it is empty, the login page displays the first-administrator registration form.
- The first account is created atomically as an administrator. Once an account exists, public first-admin registration is permanently closed for that database.
- A random JWT signing secret is generated automatically and stored in the SQLite `ai_platform_setting` table. No setup key or JWT secret needs to be copied into a web form.
- Conversation history, users, provider credentials and platform settings are stored in SQLite. Provider API keys are never returned to the browser after saving.
- New Linux installs use the persistent user data path `~/.local/share/pingtai/pingtai.db` (or `$XDG_DATA_HOME/pingtai/pingtai.db`); Windows retains its existing persistent application data directory so installed SQLite databases remain available after the rebrand. These paths do not change when a new release is extracted into a different directory.
- Existing installations keep using a non-empty saved database path. If the saved path is missing, the app checks the stable data path and then the legacy `data/pingtai.db` beside the executable before creating a new database.
- For systemd deployments, the example continues to use `/var/lib/pingtai/pingtai.db`. Set `PINGTAI_DB_PATH` explicitly when your existing database is stored elsewhere.
- The release ZIP does not contain the database. Do not delete the persistent data directory when replacing the executable. The new startup recovery checks the configured path, the saved path, the stable OS data path, the systemd path and recognized previous `pingtai*` release folders, then selects the valid SQLite database with the most existing platform records. If your old database is stored outside those locations, set `PINGTAI_DB_PATH` explicitly.
- Protect the SQLite database and its backups; they contain account hashes, provider API keys and the platform signing secret.
- Back up the database before replacing the executable. For SQLite WAL mode, stop the service before taking a file copy, or use SQLite's online backup command. Database migrations are additive and do not delete conversation records.

## AI provider management

After the first administrator signs in, open `/admin` to manage AI providers. Add one or more OpenAI-compatible providers with a display name, Base URL and API key. Save a provider, then use **Discover models** to request its `/models` endpoint. The platform stores the returned model IDs and recognizes common optional context metadata fields such as `context_length`, `context_window`, `max_model_len` and `max_input_tokens`.

Some OpenAI-compatible services return only model IDs. In that case, context length and output limits remain unknown until an administrator enters them manually. The platform does not invent missing context values. Context length is stored as provider metadata; automatic token counting and context-window truncation are separate runtime work and are not implied by a model-list response.

Choose an enabled default model and activate the provider. The active provider is loaded from SQLite when the Go process starts, so restart the service after switching providers. Chat clients use this platform default model automatically; they do not see or select provider/model credentials.

Provider API keys are stored in the SQLite database file. The database is created with owner-only file permissions (0600) and the systemd example keeps it under `/var/lib/pingtai`, owned by the service account. Protect database backups as secrets.

### Context-window budgeting

When the active default model has a context length recorded in provider model metadata, built-in web chat uses a conservative token estimate to fit the system prompt, recent history and current message into that window. It reserves output capacity and a safety margin, then keeps the newest contiguous set of complete user/assistant turns. It never splits a turn or drops the current question. If the current message and system prompt alone exceed the available input budget, the request is rejected with HTTP 413 and the user is asked to shorten the content or remove an attachment.

The estimator is intentionally model-agnostic: ASCII text is budgeted at roughly one token per three characters, CJK text at 1.5 tokens per character, and each image at a fixed 4,096-token reserve. This is a safety estimate, not the provider's exact tokenizer; actual image costs and tokenization vary by model. If the provider does not publish a context length, the platform does not invent one and continues to apply only the configured `CONTEXT_TURNS` limit. The configured output limit is reduced when necessary to fit the remaining known context window.

### Provider diagnostics

The administrator page offers two explicit checks. **Test connection** calls the provider's `/models` endpoint and reports HTTP status, latency and model count without saving changes. **Test default model** sends a short Chat Completions request capped at 8 output tokens; the confirmation dialog warns that the upstream may charge for this request. Neither check returns or logs the provider API key.


## Unified chat and image model providers (1.1.9)

Chat and image models share the same provider records in **平台管理 → 模型供应商**. Each provider stores one Base URL and one API key. In each provider's model list, administrators manually classify every enabled model as **Chat**, **Image**, or **Chat + Image**. Existing and newly discovered models default to Chat for compatibility; mark image-only models as Image, or choose Chat + Image only when the upstream model supports both endpoints.

There is no default image-model selection or image-generation enable switch in provider management. The built-in image creator lists every enabled Image-capable model and lets users switch models before each generation. Each request is routed to the selected model's owning provider and automatically uses that provider's Base URL, API key and timeout. The selected model preference is remembered in the current browser. Chat provider activation and the chat model selector only include models marked as Chat-capable.

The previous standalone image provider settings are migrated into the shared provider list on startup. The legacy table is retained for compatibility, but new image requests resolve the selected model directly from the shared provider and model records.

Authenticated API routes:

- `POST /v1/images/generations`: OpenAI-compatible image generation API; accepts the platform `MODEL_API_KEY` using `Authorization: Bearer` or `X-API-Key`, or a platform access token.
- `POST /api/v1/images/generations`: alias of the API route above.
- `POST /api/images/generations`: authenticated browser route used by the built-in image creator.
- `GET /api/images/status`: returns all enabled Image-capable models, the preferred initial selection and provider IDs. Provider API keys are never returned.

Example request:

```bash
curl -X POST "https://your-domain/v1/images/generations" \
  -H "Authorization: Bearer your-platform-client-key" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "your-selected-image-model",
    "provider_id": 1,
    "prompt": "A watercolor illustration of a quiet campus library at sunrise",
    "size": "1024x1024",
    "quality": "medium",
    "background": "opaque",
    "output_format": "png"
  }'
```

The platform accepts any enabled Image-capable model. The optional `provider_id` request field identifies the owning provider when two providers expose the same model ID; it is removed before forwarding the request upstream. If the model ID is unique, `provider_id` can be omitted. A request for a disabled or non-image model is rejected. Other image-generation parameters are forwarded to the upstream service, which validates model-specific options. The image response is passed through in OpenAI-compatible JSON format. Generated images are returned to the caller and can be downloaded from the web page; this release does not automatically archive generated outputs in the knowledge file center. Image generation is a billable upstream operation, so API callers should protect their platform API key and account for provider charges.

## Knowledge base management

Open **平台管理 → 知识库管理** to create knowledge bases, upload documents, enable or disable them for chat, and publish a document-list version snapshot. Users can turn on **使用知识库** in the chat composer and select an enabled knowledge base; retrieval is applied to each message where the switch is enabled.

Documents are stored and indexed locally in SQLite. The first implementation uses Chinese/English keyword matching over overlapping text chunks; it does not require an external embedding API and is not vector-semantic search. Supported uploads are TXT, MD, CSV, JSON, HTML, DOCX and PDF. PDF extraction uses Poppler's `pdftotext`; on Ubuntu install it with `sudo apt-get install poppler-utils`. If it is unavailable, PDF uploads return a clear extraction error rather than silently indexing empty content. DOCX is parsed directly by the Go application.

### Unified knowledge center and file center (1.1.2)

Open **知识中心** from the chat history drawer, or from **平台管理 → 知识中心** as an administrator. The same workspace has two tabs: **知识库** manages knowledge collections and their retrieval permissions; **知识文件** searches, previews, and downloads original files.

In chat, click the **知识库** toggle above the composer to enable or disable retrieval; no `@知识库` mention is required. Select the authorized knowledge base from the adjacent selector. When a response uses retrieved documents, the assistant message displays the matched source files, their knowledge-base name and matched text snippet. Each source card offers a permission-checked **下载原文件** link when the original upload is archived. These source references are persisted with the assistant message and reappear when opening conversation history.

Every document uploaded from a knowledge base is now saved once as an original file in the shared file store and linked to its knowledge-base document/chunks by a stable file ID. It immediately appears in **知识文件**, can be found by filename or extracted body text, and can be downloaded in its original format. Conversely, a file uploaded in **知识文件** can be added to a selected knowledge base; after indexing, it is available to chat retrieval whenever that knowledge base is selected in the conversation. One file can be linked to more than one knowledge base without duplicating its original bytes.

The file center stores original file bytes in a private `files/` directory beside the configured SQLite database. SQLite stores the file ID, owner identity, visibility, SHA-256, metadata, extracted-text search index, and knowledge-base links. Search supports filename and full-text matches for TXT, MD, CSV, JSON, HTML, DOCX, XLSX and PPTX. PDF full-text extraction uses Poppler `pdftotext`; if the tool is unavailable, the original PDF is still saved and remains searchable by filename. Legacy DOC/XLS/PPT and images are retained as original files and are filename-searchable; OCR and legacy binary Office parsing are not included in this release.

Files are private to the uploader by default. The uploader can choose shared visibility for all signed-in users; administrators can search, download and manage all files. Files linked to a knowledge base are also visible to users who have permission to use that base. Downloads and previews re-check the current user's identity and file permissions. Duplicate uploads by the same owner are detected by SHA-256 and reuse the existing file record. A file cannot be deleted while a knowledge base still references it. Removing a document from a knowledge base removes that retrieval link but keeps the original file in **知识文件**. Older knowledge-base documents created before this integration did not retain their original bytes; they must be uploaded again to enable original-file downloads.

Back up the SQLite database and its sibling `files/` directory together; restoring only one side is incomplete.

Knowledge-base access is configured in **知识中心 → 知识库**:

- **公共**: every authenticated user can select and retrieve the enabled knowledge base.
- **指定用户**: only the owner, administrators, and explicitly listed accounts can select and retrieve it.
- **个人私有**: only the owner and administrators can access it.

The owner and administrators can upload, delete, and manage documents. Assigned users receive retrieval-only access. The **知识中心 → 知识库** tab creates and manages knowledge bases; administrators can set shared/assigned/private access from the same workspace. Existing knowledge bases are migrated as private with their current creator retained as owner, so the migration does not broaden access to previously private documents.

## Login settings and school SSO

Open **平台管理 → 登录设置** to switch between local account/password login and school unified identity authentication. Local accounts are retained when SSO is enabled, but local password login is disabled until the administrator switches the mode back to local. When SSO mode is active, unauthenticated visits to `/login` automatically redirect to the school identity center; successful authentication returns the user to the AI conversation page.

The SSO implementation follows the OAuth2 authorization-code flow in the school integration guide:

- Authorization: `GET {CAS_BASE_URL}/oauth2.0/authorize`
- Code exchange: `POST {CAS_BASE_URL}/oauth2.0/token` with `grant_type=authorization_code`
- Profile lookup: `GET {CAS_BASE_URL}/oauth2.0/profile?access_token=...`
- Token renewal: `POST {CAS_BASE_URL}/oauth2.0/token` with `grant_type=refresh_token`
- Logout: `{CAS_BASE_URL}/logout?service={SSO_SERVICE_URL}`

Configure the CAS service URL (default `https://ids.zcvc.cn/cas`), the registered application access URL, Client ID, Client Secret, exact registered callback URL (default `https://your-domain/auth/sso/callback`), and one or more school administrator account identifiers. The application access URL and callback URL must first be registered by the school identity-platform administrator. The callback URL must exactly match the registered URL. Only the configured SSO administrator accounts can access platform-management APIs; other authenticated SSO users can use chat. The Client Secret is stored in SQLite and is never returned to the browser.

The school profile parser accepts the documented `user_info` response object (including `account`, `useraccount` and `username`) as well as the older `user` response shape. The platform does not require SSO users to be pre-created as local password accounts.

## Configuration

SQLite is the only runtime database. The server creates `data/pingtai.db` automatically (or the configured `PINGTAI_DB_PATH`) and applies non-destructive `CREATE TABLE IF NOT EXISTS` migrations. SQLite runs in WAL mode with a busy timeout; the database file and its directory must be writable by the service account. Stop the service before taking a simple file copy backup so the WAL is checkpointed.

### Generic OpenAI-compatible service (recommended)

Open /admin and add an OpenAI-compatible provider. Enter the upstream Base URL and API key, save it, then discover models. Select the enabled models and choose a default model. Activate the provider and restart the service. The first-run OpenAI-compatible environment settings are imported into this same provider list when available.

Save the supplier details first, then use **Discover models**. Discovery uses the saved Base URL and API key, requires an authenticated administrator, has a 20-second timeout and accepts up to 4 MB of model-list JSON. If the upstream does not support /models or denies access, the page reports the failure without deleting the supplier configuration. The model list supports enable/disable, manual context/output-token metadata, and an explicit interface type: Chat, Image, or Chat + Image. New discovered models default to Chat for compatibility; administrators must mark image-only models as Image. The platform's chat selector and active chat provider only include Chat-capable models. The image creator only includes enabled Image-capable models.

Enabled models and the default model are stored with the provider in SQLite. After restart they appear in the built-in chat model selector, with the default selected first. Selecting another model routes the next message to that model while retaining the conversation history. If the chosen model does not support the existing image/context format, choose a compatible model. An empty model list leaves chat unavailable until an administrator configures a provider.

This selection is for built-in web chat, not an API access-control allowlist. Standard /v1/models continues to return the upstream listing and API callers can provide any model supported by that upstream. The first selected model is used as default if no explicit default is set; otherwise the explicit default must be one of the selected models.

Supported address forms include a bare host (adds /v1), an API prefix such as https://provider.example/v1 or https://provider.example/compatible-mode/v1, and a full https://provider.example/api/v3/chat/completions URL. A trailing slash does not duplicate the path. Query parameters on the configured URL are preserved. Local services without authentication may leave the upstream API key blank.

Equivalent environment values for deployments without a saved web configuration:

       CHAT_PROVIDER=openai
       OPENAI_BASE_URL=https://provider.example/v1
       OPENAI_API_KEY=your-upstream-api-key
       OPENAI_MODEL=your-model-id
       OPENAI_MODELS=your-model-id,another-model-id
       OPENAI_TIMEOUT_SECONDS=180
       OPENAI_MAX_TOKENS=0
       OPENAI_SYSTEM_PROMPT=
       CONTEXT_TURNS=20
       MODEL_API_KEY=your-platform-client-key

The upstream API key is used only between this server and the provider. The separate MODEL_API_KEY is what external clients use to call this platform. Set it in the service environment before connecting an OpenAI client.

OPENAI_MAX_TOKENS and OPENAI_SYSTEM_PROMPT apply only to this platform's web chat. A zero output limit leaves the decision to the upstream (recommended for reasoning models and providers with different token-limit parameters). Standard API requests retain the caller's own generation parameters and system/developer messages.

This is OpenAI-compatible API routing, not a universal protocol converter. Chat providers must expose an OpenAI-compatible Chat Completions endpoint. The built-in image creator uses the same saved provider Base URL and API key as the selected Image-capable model, and sends requests to the OpenAI-compatible Images API `/images/generations` endpoint. It is suitable only when the provider actually supports both the selected model and that endpoint. Native Anthropic Messages, Gemini generateContent, Azure api-key authentication, OpenAI Responses, embeddings and audio are not implemented here. Chat images, tools, JSON schema and other capabilities still require support from the chosen chat model/provider. No automatic fallback, parameter guessing or retry is performed, to avoid duplicate charges or silently changing request semantics.

### Legacy CTYun service

For Xirang/OpenAI-compatible Bearer authentication, set the exact endpoint, API key and model ID from the CTYun console:

       CHAT_PROVIDER=ctyun
       CTYUN_AUTH_MODE=bearer
       CTYUN_API_URL=https://your-ctyun-endpoint/v1/chat/completions
       CTYUN_API_KEY=your-app-key
       CTYUN_MODEL=your-model-id

For a Star MaaS service using HMAC-SHA256 signing, set CTYUN_AUTH_MODE=signature and provide CTYUN_APP_ID, CTYUN_APP_KEY, CTYUN_REGION and any order/knowledge-base values required by that API.

The CTYun login page is not an API credential. Obtain the endpoint and credentials from the corresponding model service in the CTYun console.

## API

- POST /v1/chat/completions: OpenAI-compatible chat proxy, including SSE streaming.
- GET /v1/models: upstream model listing. If the upstream returns 404/405 and a default model is configured, returns a list containing that model instead. Authentication/rate-limit failures are not hidden by this fallback.
- /api/v1/chat/completions and /api/v1/models are equivalent aliases; /model/chat/completions is retained.
- GET /api/health: process and database health.
- Local authentication, conversation history, provider management, local knowledge-base management and school OAuth2 SSO are available under /auth, /agents and /admin. Knowledge documents and published version snapshots are stored in SQLite.

Use `Authorization: Bearer <MODEL_API_KEY>` (or X-API-Key). A valid platform access token is also accepted. Invalid credentials return HTTP 401 with an OpenAI-style error object. Invalid OpenAI request JSON/messages return HTTP 400; upstream status, JSON response, SSE data and [DONE] markers pass through without vendor-specific wrapping. Retry-After is preserved for rate-limit responses. The maximum proxy request body is 10 MB.

For the official Python SDK (install `openai` in the calling application):

```python
from openai import OpenAI

client = OpenAI(
    base_url="http://127.0.0.1:5050/v1",
    api_key="your-platform-client-key",
)
messages = [{"role": "user", "content": "Remember that my name is Alice."}]
first = client.chat.completions.create(model="your-model-id", messages=messages)
messages.append(first.choices[0].message.model_dump(exclude_none=True))
messages.append({"role": "user", "content": "What is my name?"})

for chunk in client.chat.completions.create(
    model="your-model-id", messages=messages, stream=True
):
    if chunk.choices and chunk.choices[0].delta.content:
        print(chunk.choices[0].delta.content, end="", flush=True)
```

### Context and multi-turn conversations

- Standard /v1/chat/completions is stateless, as in OpenAI. The client sends the complete `messages` history each time. The platform does not invent a conversation ID, store these API messages, inject prompts or truncate them. System/developer/user/assistant/tool messages, tool_calls/tool_call_id, multimodal content arrays, tools, tool_choice, response_format, stream_options and provider extension parameters are preserved. Tool execution is the calling application's responsibility.
- The built-in web chat uses authenticated `/agents` routes. Its conversation and messages are stored in SQLite and restored after service restart. Only successful completed turns are added to future model context; failed/in-progress requests and their error messages are excluded. Each conversation is scoped to its owning user.
- CONTEXT_TURNS controls the number of complete previous web-chat turns (default 20). `0` sends all successful stored turns; 1-1000 sends only the most recent turns. This is a turn limit, not a tokenizer or an unlimited model context window. If input exceeds the upstream token window, reduce the history setting or start a new conversation. Standard API requests are not affected by this setting.
- Web image attachments retain their structured image_url content in the new ai_message_context table, so subsequent turns can still refer to them. Existing historical images saved only as an image placeholder cannot be reconstructed. TXT attachment text is included in context. Web chat displays text/reasoning, not an autonomous tool execution loop; use the standard API for tools and client-managed streaming.

### Verification

`go test ./...` covers proxy paths, auth/error envelopes, parameter/context preservation and incremental SSE delivery. The bootstrap tests verify that the first account is atomically created as administrator and that public first-admin registration closes after the first successful registration. Conversation repository tests verify history isolation and deletion.

For the optional official Python SDK interoperability test, set PINGTAI_TEST_PYTHON to a Python executable with `openai` already installed, then run `go test -count=1 -v ./internal/httpapi`. It uses a local mock upstream to verify SDK completion, streaming, model listing, tool-call response parsing and typed errors. This does not require a paid provider or prove availability of any particular external vendor.

## Security

Do not commit or share .env or the SQLite database. The database contains account password hashes, provider API keys and the platform JWT signing secret. Protect database backups and restrict file permissions.

