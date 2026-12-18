coming soon

## ローカルで動作チェックする

前提: Go / Node.js / pnpm が PATH にあること。

```sh
# macOS / Linux(Git Bash でも可)
bash ./scripts/dev.sh
```

```powershell
# Windows PowerShell(実行ポリシーで止まる場合は
# powershell -ExecutionPolicy Bypass -File .\scripts\dev.ps1)
.\scripts\dev.ps1
```

API(`http://localhost:8080`)と web(`http://localhost:4321`)がまとめて起動し、
Ctrl+C で両方止まります。初回はローカル確認用の資格情報を `.env.local`
(gitignore 済み)に自動生成し、管理画面(`http://localhost:8080/admin/`)の
パスワードを起動時に表示します。初期設定ではパスワードのみでログインでき、
二段階認証は設定が済んでから後付けできます(`make secrets-totp`)。
管理画面へはメニューの「管理画面」タブのほか、web 側の
`http://localhost:4321/admin` からも入れます(api 側へ自動で誘導されます)。

オプション: `--api-only` / `--web-only` / `--reset-secrets`
(PowerShell は `-ApiOnly` / `-WebOnly` / `-ResetSecrets`)。
ポート変更は `API_PORT` / `WEB_PORT`(PowerShell は `-ApiPort` / `-WebPort`)。

自動テストは `make test`、ビルドは `make build`。

`env: 'bash\r': No such file or directory` と出る場合は、作業ツリーの
`scripts/dev.sh` が CRLF 改行になっている(Windows 側で clone / pull した
ときに起きる)。改行コードは `.gitattributes` で LF に固定済みなので、
pull したうえで既存ファイルを取り直せば直る。ローカルの変更が無いことを
`git status` で確認してから、リポジトリのルートで次を実行する。

```sh
git pull
rm scripts/dev.sh Makefile
git restore scripts/dev.sh Makefile
bash ./scripts/dev.sh
```
