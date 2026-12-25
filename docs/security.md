# Security

To report a vulnerability, see [SECURITY.md](../SECURITY.md).

## What the server does

- **Access levels and zones.** `GSLBME_ACCESS` and `GSLBME_ZONES` are checked in the server, not in the prompt. See
  [Configuration](configuration.md#access-levels).
- **Confirmation.** `delete_zone` and `delete_geohost` need the name a second time, and the assistant is told to fill it in only after you
  agreed. This stops accidents, not a determined assistant. The real protection is the access level.
- **Publishing.** Changes are published at once unless the assistant says `publish: false`. If the zone or geohost already had unpublished
  changes, nothing is published and the result says so.
- **Secrets.** The API password, and the passwords and keys inside health checks and alerts, never reach the assistant or the log.
- **Network.** The API must be reached over HTTPS, except on the same machine. Redirects are not followed, because they could send the
  password somewhere else.
- **Changes finish.** A change that has begun is completed even if the client disconnects, and changes run one at a time. A change that
  fails is never repeated by itself.

## What it does not protect against

- **A wrong request.** With `write`, the assistant can delete all records and all targets one by one. Read what the client shows before you
  agree, and do not allow the changing tools without a question.
- **Instructions hidden in data.** Records and names can contain text written by others, and so can web pages or files that the assistant
  reads in the same conversation. The server tells the assistant to treat them as data, but no assistant is immune. Use `read` when you
  combine it with content you do not trust.
- **Whoever has the password.** The API password opens the whole account. The limits above are limits of this server, not of the password.
- **What the client does with the data.** Records, addresses and statistics are sent to the provider of the model that you use.

## Good habits

- Start with `read`. Use `write` when you need it, and `full` only for the moment you need it.
- Set `GSLBME_ZONES` when the account has zones that the assistant has nothing to do with.
- Prefer `GSLBME_PASSWORD_FILE`, with a file that only you can read, to a password in a configuration file.
- Put DNS changes that need review in version control instead, for example with an infrastructure as code tool.
