# Answers of a real Docker daemon

Recorded on 2026-12-17 from Docker Desktop 29.10.1 (API 1.57, oldest
1.40) on a Mac, over its socket, byte for byte, about objects made for
the recording and removed after it: the image `broom-fixture` with the
tags `one` and `two`, built from scratch in three steps; the stopped
container `broom-fixture-c` made from it; the volume
`broom-fixture-vol`; and a build of two steps kept as build cache
only. `system-df.json` is the daemon's answer with every object of
the Mac's own taken out and nothing else changed: each object stays as
the daemon wrote it. `images-dangling.json` is the shape of an answer
with no dangling image.

| File | Request |
|---|---|
| `version.json` | `GET /version` |
| `system-df.json` | `GET /v1.44/system/df` |
| `system-df-v1.99-400.json` | `GET /v1.99/system/df`: a version the daemon does not speak |
| `images-dangling.json` | `GET /v1.44/images/json?filters={"dangling":["true"]}` |
| `image-inspect.json` | `GET /v1.44/images/<ID>/json` |
| `image-inspect-gone-404.json` | the same, once the image was gone: status 404 |
| `containers-ancestor.json` | `GET /v1.44/containers/json?all=1&filters={"ancestor":["<ID>"]}` |
| `image-delete-by-id-409.json` | `DELETE /v1.44/images/<ID>` while the container used it: status 409 |
| `image-delete-tag-two.json` | `DELETE /v1.44/images/broom-fixture:two` |
| `image-delete-tag-one.json` | `DELETE /v1.44/images/broom-fixture:one`, the last tag |
| `build-prune-kept.json` | `POST /v1.44/build/prune` of the first record of the image's build alone, while the two built on it were there |
| `build-prune-five.json` | `POST /v1.44/build/prune` of all five records in one request |

The stand-in daemon (`sim.go`) writes its answers from these: each
object it writes has the keys of the recorded one, in the same order,
" Parents" with its space included.
