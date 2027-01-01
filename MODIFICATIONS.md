# Modifications

This repository is a modified version of [ARTEX](https://github.com/BaaRai/ARTEX),
maintained for OleaObscura. It is based on ARTEX v0.7.3
(`13afe834033e8f46014b60936cf97fd27581476d`) and remains under the
[GNU Affero General Public License v3.0](LICENSE). The ARTEX authors and
contributors keep their copyright. OleaObscura is not affiliated with or endorsed
by them.

`main` holds unmodified upstream releases. `oleaobscura` holds the changes below.

| Date | Change |
| --- | --- |
| 2027-01-01 | OleaObscura theme, fonts, logo and product name in the web UI; license and source notice on the sign-in, setup and main pages |
| 2027-01-01 | `ARTEX_SANDBOX_INSTANCE`, and own Compose project, image, network and port defaults, so this build can run beside an original ARTEX install |
| 2027-01-01 | Engagement records: authorization, signatory, testing window and exclusions per client, enforced on tasks, with an append-only log |

The OleaObscura name and mark are not licensed under the AGPL. The bundled fonts
are under the SIL Open Font License 1.1 (`web/src/brand/fonts`).

Anyone who can use a running copy over a network must be able to get the source of
that exact version. The notice links to the `oleaobscura` branch. A deployment that
carries other changes must set `NEXT_PUBLIC_SOURCE_URL` at build time.

## Engagement records

A task runs only while every client (company) it is linked to has a record in force
and its testing window is open. Records are kept on the Engagement records page.

| When | Check |
| --- | --- |
| Task created, by an operator or an agent | Refused and logged without a valid record |
| Resume, rerun, follow-up | Refused and logged |
| Queued task | Waits until the record allows it |
| Running task | Checked every 30 seconds; paused and logged, never resumed by itself |
| Each sandbox command and proxied connection | Refused and logged |

- A subtask is bound to the clients of the task that created it. `parent_ref`, which
  the model writes, lends no authorization.
- Exclusions are added to the block rules of every task of the client. They take
  domains (with subdomains), IP addresses and CIDR ranges.
- The signed document is not uploaded. The browser computes its SHA-256, and only the
  name and fingerprint are stored. Keep the original.
- Records, exclusions and log entries cannot be edited or deleted through the
  application; database triggers refuse it. A database administrator still can. A
  client with a record cannot be deleted.
- With `ARTEX_SANDBOX=off` the per-command check does not apply. The other rows do.
- `ARTEX_REQUIRE_ENGAGEMENT=off` disables the checks, but not the exclusions.

**Upgrade:** the database change is one-way, so back up the database first. Tasks that
were running are paused at the first start, because no client has a record yet.

## Running beside an original ARTEX install

Use a separate checkout with its own `.env`; do not copy the original's `.env`,
`data/` or `keys/`. `docker-compose.yml` then separates the two:

| | Original | This build |
| --- | --- | --- |
| Compose project (containers, database volume) | checkout directory name | `oleaobscura` |
| Panel, recording proxy | 8787, 8788 | 8797, 8798 (`ARTEX_PANEL_PORT`, `ARTEX_PROXY_PORT`) |
| Images | `artex*:local` | `oleaobscura*:local` |
| Shared networks | `egress-net`, `capture-net` | `oleaobscura-egress-net`, `oleaobscura-capture-net` |
| Sandbox owner label | `artex-runner` | `artex-runner-oleaobscura` |
| Sandbox names for task 1 | `artex-worker-1`, `artex-egress-1` | `artex-worker-oleaobscura-1`, `artex-egress-oleaobscura-1` |

Do not clear `ARTEX_SANDBOX_INSTANCE`. Without it both runners claim the same
sandboxes: a starting runner removes the egress proxies of the other install, and
its panel deletes the workers of tasks it does not know.

- `docker-compose.ghcr.yml` runs the original upstream images. Do not use it here.
- Browsers share cookies between ports of one host name. Open one install as
  `localhost` and the other as `127.0.0.1`, or the theme and sign-in state mix.
- Other commands and documents in this repository still name port 8787.
