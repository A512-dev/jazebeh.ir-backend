# Multimedia downloads keep the original upload filename

1. Problem: every multimedia download flow replaced the recorded name with
   `filepath.Base(stored_path)`, so clients received the generated storage
   basename (`<uuid><ext>`). The uploaded name was already persisted in
   `multimedia_assets.original_filename`, so the rename was read-path only.
2. Resolver: `multimediaDownloadFilename` in `business_flow/multimedia_flow.go`
   returns the recorded name, normalises Windows and POSIX separators through
   `filepath.Base`, falls back to the stored basename when the recorded name is
   empty, `.` or `..`, and returns `<uuid><ext>` when only an extension was
   stored.
3. Flows: customer (`DownloadMultimedia`), admin
   (`DownloadMultimediaByAdmin`), and bot (`DownloadMultimediaByBot`) now take the
   filename from the resolver while continuing to derive `Content-Type` from the
   stored basename.
4. Header: handlers render `Content-Disposition` through
   `attachmentContentDisposition` (`app/handlers/content_disposition.go`) instead
   of concatenating `"attachment; filename="+filename`, which truncated names at
   the first space and emitted raw UTF-8 for Persian names. The helper quotes
   RFC 6266 tokens correctly, strips control characters, and sends non-ASCII
   names as an ASCII `filename` fallback plus an RFC 5987
   `filename*=utf-8''` parameter. It deliberately avoids Fiber's `c.Attachment`,
   whose ASCII encoder converts spaces to `+` (`fasthttp.AppendQuotedArg`).
5. Client-visible impact: all three download routes save the file under the
   uploaded name. `Content-Type` derivation and preview endpoints
   (`inline; filename=preview.jpg`) are unchanged; no schema, storage-layout or
   DTO change is involved, and existing rows need no backfill.
6. Validation: `go build ./...`, `go test ./business_flow -run
   TestMultimediaDownloadFilename`, and `go test ./app/handlers -run
   'TestAttachmentContentDisposition|TestMultimediaDownload'` pass. `make
   ci-test-unit` covers `./business_flow/...` only, so the new handler tests are
   run explicitly.
