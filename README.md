# Uploads

## How a file gets uploaded (one request, server-side)

```
browser file -> POST /upload (raw bytes, no multipart)

  1. sniff magic bytes (first 512B)         -> block html/js/svg/exe
  2. S3 put to quarantine bucket            -> key = uuid + ext (metadata .blob)
  3. save metadata (files row)              -> status 'pending'  (temporary)
  4. finalize update                        -> clean:   copy to clean bucket, status 'clean'
                                               blocked:  status 'insecure', stays in quarantine
```

Finalize = step 4. Pending rows that never reach clean/insecure are broken uploads — that's what a cleanup job would sweep.

Response (view result):

```json
{
  "file_id": "...",
  "display_name": "photo.png",
  "status": "clean",
  "url": "http://localhost:9002/clean-cdn/<uuid>.png?X-Amz-Signature=...",
  "download_url": "...&response-content-disposition=attachment; filename=photo.png"
}
```

- `url` — view link: signed inline (protected) or plain CDN (public)
- `download_url` — download link: attachment with the ORIGINAL name
- metadata keeps: `name`, `ext`, `uploadedDate`, `state`, `blob` (the bucket key), optional `user`

## Upload one file

```bash
curl -s -X POST "http://localhost:5000/upload?name=pix.png&public=true" \
  -H "Content-Type: image/png" --data-binary @pix.png
```

`?public=true` -> state `public`. Without it -> user-bound (`useronly`) when a user is set, else `protected`.

## Multi upload

Sequential posts — the frontend queues files and sends them one after another:

```bash
for f in a.png b.png c.png; do
  curl -s -X POST "http://localhost:5000/upload?name=$f" \
    -H "Content-Type: image/png" --data-binary "@$f"
done
```

## Viewing

```bash
curl "http://localhost:5000/view?state=public"      # finalized, public, no auth
curl "http://localhost:5000/view?state=protected"   # finalized, protected+useronly, must be logged in
curl "http://localhost:5000/view?state=useronly"    # finalized, bound to the logged-in user
curl "http://localhost:5000/view?id=<fileId>"       # one file
```

## What's missing / wrong

1. **Auth is flag-based, by design for now.** `/auth` returns logged state; `useronly` = files of the logged user; dev runs on a seed account (`demo`, set by middleware). Limits: `fb5.Logged` is process-global (one login = everyone logged), restart wipes it, no cookie/token — a real session would replace the middleware's hardcoded `demo` with the actual identity.
2. **Cleanup job** for pending rows + orphaned quarantine objects — designed for, not implemented.
3. **Insecure files** blocked by default in `View` — list shows warning, no URL unless opted in.
