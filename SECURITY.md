# Security

## Report a vulnerability

Please do not open a public issue. Use **Security → Report a vulnerability** in this repository. You get an answer within 14 days.

Only the latest version receives fixes.

## What the service protects

- **The passToken** gives access to the whole Xiaomi account. It is read from the environment and sent only to `account.xiaomi.com`. A renewed one, and those of accounts from the web interface, are stored in `token.json` and `account-*.json` with mode 600. It is never logged and is not part of a backup.
- **The login at Huawei** gives access to the health data of the account. The app passes a code that works once to the service, which stores the tokens in `huawei-*.json` with mode 600 and sends them only to the health servers of Huawei. They are never logged and are not part of a backup.
- **The health data** is stored unencrypted in the data directory, for the owner of the process only. Encrypt the disk if that matters to you.
- **The endpoint** needs a login with OAuth or a bearer token of at least 32 characters, compared in constant time and accepted in the header only. The service does not offer TLS: put it behind a TLS proxy and do not expose its port.
- **Apps connected with OAuth** never see `MCP_TOKEN`. Their access lasts one hour and is renewed with a token that works once. Using an old one again ends the access, and so does disconnecting the app or 90 days without use. Everybody can register an app, but it gets nothing before a user allows it. The page shows the host that gets the access: only allow it if you have started the connection yourself.
- **People** are kept apart by own databases and own tokens. The owner can see everybody.
- **Passwords** need at least 10 characters and are stored as PBKDF2 hashes, also in backups. After 5 wrong ones an address has to wait up to 15 minutes. A new password ends all sessions, but not the access of apps: disconnect those in the web interface.
- **The first login** with `admin` and `changeme` only works as long as there is no data and no password. Until then, everybody who reaches the service can become its owner. With `MCP_TOKEN` the token is needed instead.
- **The web interface** is open to everyone who reaches the service, but shows nothing without a login. The session is a signed cookie that scripts cannot read and other sites cannot use.
- **The file `secret`** in the data directory is the source of all keys, with mode 600. A configured `MCP_TOKEN` is copied to it. Without `MCP_TOKEN` in the configuration it gives no access any more, but keep it confidential.
- **The upload key** in the QR code can add data but not read any. It stays valid until the secret changes, so treat the page behind a connect link as confidential.

Requests go to hosts of Xiaomi and Huawei over HTTPS only, also after redirects. The container needs no capabilities, no writable file system apart from `/data`, and no root user.

RC4 and SHA-1 appear in the code because Xiaomi's protocol prescribes them. TLS provides the actual protection.

If a token leaked: change your password at the vendor, which should end all sessions, and start once with a new `MCP_TOKEN`, which ends all connections.
