# threerouter API 接入文档

> 只需配置 **base_url、API Key、model** 三项，即可调用文本、生图、生视频、音频等能力。
> 服务端按 `model` 自动路由，调用方无需关心上游厂商与账号配置。遵循openai标准接口，可以复制文档让agent帮你集成生图生视频功能。

---

## 1. 快速开始

| 项目 | 说明 |
|---|---|
| `base_url` | `https://www.threerouter.com/v1`（**必须以 `/v1` 结尾**；以服务方提供的站点地址为准） |
| `api_key` | 控制台「API 密钥」页创建，形如 `sk-xxxxxx` |
| `model` | 例如 `qwen-image-3.0`、`seedance-2.5`、`happywan`、`wan3.0-video` |

所有请求使用 Bearer 认证：

```http
Authorization: Bearer sk-xxxxxx
Content-Type: application/json
```

查看当前 Key 可用模型：

```bash
curl https://www.threerouter.com/v1/models \
  -H "Authorization: Bearer sk-xxxxxx"
```

---

## 2. 接口一览

| 用途 | 请求 | 说明 |
|---|---|---|
| 生图 | `POST /v1/images/generations` | 提交后同步返回图片地址列表 |
| 图生图 | `POST /v1/images/edits` | 支持传参考图 URL 或上传本地图片 |
| 生视频 | `POST /v1/videos/generations` | 提交任务，返回任务 ID；也可写 `POST /v1/videos` |
| 查视频任务 | `GET /v1/videos/{id}` | 查询 `processing` / `succeeded` / `failed` / `cancelled` 及产物地址 |
| 下载视频 | `GET /v1/videos/{id}/content` | 302 跳转到真实地址 |
| 统一媒体入口 | `POST /v1/media/generations` | 一个端点按 `model` 提交图片 / 视频 / 音频，返回任务结构 |
| 查统一媒体任务 | `GET /v1/media/{id}`、`GET /v1/media/{id}/content` | 与 `/v1/videos/{id}` 查同一张任务表 |
| 文本对话 | `POST /v1/chat/completions` | 常规对话与流式输出 |
| 模型列表 | `GET /v1/models` | 返回当前可用模型 |
| 语音合成 | `POST /v1/audio/speech` | 同步返回音频字节 |
| 语音转写 | `POST /v1/audio/transcriptions`、`/v1/audio/translations` | 音频转文字 |
| 异步生图 | `POST /v1/images/generations/async` | 返回 `task_id`，用 `GET /v1/images/tasks/{task_id}` 查询 |
| 批量生图 | `POST /v1/images/batches` 及子路由 | 一次提交大量图片任务，见第 7 节 |

**怎么选**：
- 生图：用 `POST /v1/images/generations`（图生图用 `/v1/images/edits`），请求即返回结果。
- 生视频：用 `POST /v1/videos/generations`，默认返回任务 ID 后轮询；不想写轮询就在地址后加 `?wait=1800`。
- 只想维护一套提交逻辑：用 `POST /v1/media/generations`，只换 `model` 即可覆盖图片、视频、音频。

---

## 3. 模型与模态

服务端按 `model` 名自动判定模态（图片 → 视频 → 音频 → 文本）。实际可调用的模型以 `GET /v1/models` 返回为准，模型名大小写不敏感。

| 模态 | 常用模型 | 对应端点 |
|---|---|---|
| 图片 | `qwen-image-3.0`、`qwen-image-3.0-pro`、`minimax-image-01`、`image-01`、`gpt-image-2`、`dall-e-3`、`doubao-seedream-*` | `/v1/images/generations` |
| 视频 | `seedance-2.5`、`seedance-2.0-mini`、`happywan`、`wan3.0-video`、`wan2.2-t2v-plus`、`minimax-h3`、`minimax-hailuo-*` | `/v1/videos/generations` |
| 音频 | `tts-1`、`speech-01`、`qwen-audio-3.1-tts-flash`、`cosyvoice-*` | `/v1/audio/speech` |
| 文本 | `gpt-4o`、`claude-*`、`deepseek-*`、`gemini-*`、`kimi-*` | `/v1/chat/completions` |

- 生图省略 `model` 时默认 `qwen-image-3.0`；生视频省略 `model` 时默认 `seedance-2.0-mini`。
- 把图片模型发到视频端点（或反之）会收到明确的 400 提示，告知应使用的端点。

---

## 4. 生图

### 请求示例

```bash
curl https://www.threerouter.com/v1/images/generations \
  -H "Authorization: Bearer sk-xxxxxx" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "qwen-image-3.0",
    "prompt": "一只在屋顶上的橘猫，电影感光影",
    "size": "1024x1024"
  }'
```

Python 示例：

```python
from openai import OpenAI

client = OpenAI(base_url="https://www.threerouter.com/v1", api_key="sk-xxxxxx", timeout=600)
img = client.images.generate(model="qwen-image-3.0", prompt="一只橘猫", size="1024x1024")
print(img.data[0].url)
```

### 返回示例（HTTP 200，同步返回）

```json
{
  "created": 1757745600,
  "data": [
    { "url": "https://dashscope-a717.oss-accelerate.aliyuncs.com/.../a.png?Expires=..." }
  ]
}
```

### 请求参数

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `model` | string | 否 | 图片模型名，缺省 `qwen-image-3.0` |
| `prompt` | string | 是 | 提示词 |
| `size` / `resolution` | string | 否 | `1024x1024`、`1280x720`、`1:1`、`16:9`、`2K`、`4K` 等；不传时以上游真实输出尺寸计费 |
| `n` | int | 否 | 生成张数（各模型上限不同，超出自动收敛） |
| `response_format` | string | 否 | `url`（默认）或 `b64_json`（裸 base64，无 `data:` 前缀） |
| `image` / `image_url` / `image_urls` | string \| array \| object | 否 | 参考图，支持裸 URL、`{"url":"..."}` 或数组 |
| `negative_prompt`、`seed` | string / int | 否 | 负面提示词、随机种子 |

其余厂商专有字段（如 `prompt_extend`、`watermark`、`subject_reference`）原样透传。
图生图可用 `POST /v1/images/edits`，支持 multipart 上传本地图片文件：

```python
edited = client.images.edit(
    model="qwen-image-3.0",
    image=open("cat.png", "rb"),
    prompt="换成水墨风格",
)
print(edited.data[0].url)
```

- 超时建议 **≥ 600 秒**（部分图像模型默认开启提示词扩展与思考模式）。
- 返回的图片地址多为临时签名链接，请业务侧及时转存。

---

## 5. 生视频

### 提交 → 查询 → 下载

```bash
# 1) 提交任务（提交超时建议 ≥ 300 秒，保险 600 秒）
curl -X POST https://www.threerouter.com/v1/videos/generations \
  -H "Authorization: Bearer sk-xxxxxx" -H "Content-Type: application/json" \
  -d '{
    "model": "seedance-2.5",
    "prompt": "海浪拍打礁石，慢镜头",
    "resolution": "720p",
    "duration": 5
  }'
# HTTP 202
# {"id":"vid_xxxx","status":"processing","model":"seedance-2.5","created_at":"..."}

# 2) 查询任务（建议 3~5 秒一次，单次超时 30 秒，整体等待 10 分钟以上）
curl https://www.threerouter.com/v1/videos/vid_xxxx \
  -H "Authorization: Bearer sk-xxxxxx"
# {"id":"vid_xxxx","status":"succeeded","model":"seedance-2.5",
#  "url":"https://.../a.mp4","created_at":"...","finished_at":"..."}

# 3) 下载（可选，302 跳转到真实地址）
curl -L https://www.threerouter.com/v1/videos/vid_xxxx/content \
  -H "Authorization: Bearer sk-xxxxxx" --output out.mp4
```

`status` 取值：`processing` / `succeeded` / `failed` / `cancelled`。失败时带 `error` 字段，说明失败原因。

### 不想写轮询：加 `?wait=1800`

```bash
curl -X POST "https://www.threerouter.com/v1/videos/generations?wait=1800" \
  -H "Authorization: Bearer sk-xxxxxx" -H "Content-Type: application/json" \
  -d '{"model":"seedance-2.5","prompt":"海浪拍打礁石","resolution":"720p","duration":5}'
```

`wait` 单位为秒，上限 1800。N 秒内出片就直接返回 `succeeded` 与 `url`；超时则仍返回 `processing`，再按上一步轮询即可。

### Python 示例

```python
import time, requests

BASE = "https://www.threerouter.com/v1"
HEADERS = {"Authorization": "Bearer sk-xxxxxx", "Content-Type": "application/json"}

task = requests.post(
    f"{BASE}/videos/generations", headers=HEADERS, timeout=600,
    json={"model": "seedance-2.5", "prompt": "海浪拍打礁石", "resolution": "720p", "duration": 5},
).json()
task_id = task["id"]

while True:
    result = requests.get(f"{BASE}/videos/{task_id}", headers=HEADERS, timeout=30).json()
    if result["status"] in ("succeeded", "failed", "cancelled"):
        break
    time.sleep(4)

if result["status"] == "succeeded":
    print(result["url"])
else:
    raise RuntimeError(result.get("error", result["status"]))
```

### 请求参数

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `model` | string | 否 | 视频模型名，缺省 `seedance-2.0-mini` |
| `prompt` | string | 是 | 提示词 |
| `resolution` / `size` | string | 否 | `480p` / `720p` / `1080p`；大小写自动归一 |
| `duration` / `duration_sec` / `duration_seconds` / `seconds` | int \| string | 否 | 时长（秒），支持 `5`、`"5"`、`"5s"`、`"5 秒"`；不传用模型默认 |
| `image` / `image_url` | string | 否 | 图生视频首帧图片地址 |
| `media` | array | 否 | 精细控制：首帧 / 尾帧 / 参考图 / 参考视频 / 参考音频 |
| `ratio`、`seed` | string / int | 否 | 画面比例（部分模型必填）、随机种子 |

图生视频（首帧）：

```json
{"model": "wan3.0-video", "prompt": "猫跳起来", "image": "https://example.com/cat.png"}
```

首尾帧：

```json
{"model": "wan3.0-video", "prompt": "猫从左跳到右",
 "media": [{"type": "first_frame", "url": "https://example.com/a.png"},
           {"type": "last_frame", "url": "https://example.com/b.png"}]}
```

参考素材支持公网 `http(s)://` 地址；Seedance / ZeroCut 链路上的 `data:<mime>;base64,...` 会由服务端自动转成公网临时地址再提交，无需自建图床。请求体上限 32MB，单文件 ≤ 128MB。

- 按上游真实返回时长（秒）计费；任务失败不计费。
- 提交超时设 60 秒会导致客户端断开、服务端报 `502 context canceled`，请设足超时。
- 建议对同一业务请求附带唯一 `Idempotency-Key` 头，防止网络重试导致重复提交与重复扣费。

---

## 6. 统一媒体入口

`POST /v1/media/generations` 一个端点按 `model` 自动分派图片 / 视频 / 音频，返回统一任务结构：

```json
{
  "id": "vid_xxxx",
  "status": "processing",
  "model": "seedance-2.5",
  "url": "",
  "urls": [],
  "created_at": "2026-12-29T08:00:00Z"
}
```

查询用 `GET /v1/media/{id}`，下载用 `GET /v1/media/{id}/content`。请求参数与第 4、5 节相同。适合不想按模态区分路径的调用方。

---

## 7. 异步与批量生图

| 场景 | 端点 | 返回 |
|---|---|---|
| 单张 / 少量 | `POST /v1/images/generations` | 同步返回图片地址列表 |
| 批量 | `POST /v1/images/batches`，子路由 `/{id}`、`/{id}/items`、`/{id}/download`、`/{id}/cancel` | 批量任务结构 |
| 异步 | `POST /v1/images/generations/async` | `{task_id, poll_url}`；用 `GET /v1/images/tasks/{task_id}` 查询 |

---

## 8. 音频

```bash
curl https://www.threerouter.com/v1/audio/speech \
  -H "Authorization: Bearer sk-xxxxxx" -H "Content-Type: application/json" \
  -d '{"model":"tts-1","input":"你好，世界","voice":"alloy"}' --output out.mp3
```

同步返回音频字节，`Content-Type` 按真实格式返回。语音识别与音色相关能力见 `docs/client-api-guide.md`。

---

## 9. 错误码

统一返回以下结构：

```json
{"error": {"message": "...", "type": "invalid_request_error", "code": "..."}}
```

| HTTP | 含义与处理建议 |
|---|---|
| 400 | 参数不合法或模态用错端点；按 `message` 提示修改 |
| 401 | API Key 无效，检查 `Authorization` 头 |
| 402 | 余额不足，充值后重试 |
| 403 | 当前 Key 未开通该能力，联系服务方 |
| 404 | 端点或模型在当前配置下不支持 |
| 409 | 任务被取消，重新提交即可 |
| 429 | 限流：**读取 `Retry-After` 响应头后退避重试**，不要立即重试 |
| 502 | 上游失败或客户端提前断开；含 `canceled before upstream responded` 时请调大超时 |
| 503 | 暂无可用渠道，稍后重试 |
| 504 | 等待窗口内未出图，响应消息含任务 ID，可用 `GET /v1/media/{id}` 查询结果 |

错误信息均为英文，便于程序识别与日志排查。

---

## 10. 接入检查清单

- [ ] `base_url` 以 `/v1` 结尾（不是站点根域）
- [ ] 生图超时 ≥ 600 秒；生视频**提交**超时 ≥ 300 秒（建议 600 秒）
- [ ] 视频实现轮询（3~5 秒一次），或加 `?wait=1800`；单次轮询超时 30 秒
- [ ] 产物地址是临时签名，及时转存
- [ ] 429 按 `Retry-After` 退避；5xx 指数退避并附带 `Idempotency-Key`
- [ ] 先 `GET /v1/models` 确认当前 Key 可用模型

