# Cloudflare で動かす（テスト環境）

Cloudflare だけで memoria を動かすための作業メモです。デモ（memoria-try）はこれで公開しています。チームの共有の Supabase にはつなぎません。
前に使っていた Render へ公開する設定（`Dockerfile`・`render.yaml`）は消しました（Render のサービスそのものは、Render の管理画面で止めます）。
無料プランのまま、クレジットカードを登録しないで使えます。

## 仕組み

| 部分 | 手元の開発（`backend/`） | Cloudflare（このフォルダ） |
|---|---|---|
| 画面（`web/dist`）・家具と壁紙・舞台・建物の GLB・サンプルの作品 33 点 | Go のサーバーが配る | **静的ファイル**（Workers Static Assets）。Worker を通らずに配られる |
| API（`/api`） | Go（net/http + pgx） | **Durable Object**（`Museum`。Go を Wasm にして、手元と同じ HTTP ハンドラーを動かす） |
| データベース | PostgreSQL（Docker か Homebrew。共有の Supabase にもつなげる） | Durable Object の中の **SQLite** |
| 登録した写真・GLB・おもいで（`/media`） | サーバーを動かしている PC のディスク | Durable Object の SQLite（1 MB ずつに分けて入れる。消えない） |

- 入口の Worker（`cloudflare/worker/index.js`）は、`/api` と `/media` を Durable Object に渡すだけです。
  - ただし `/media` のうち、サンプルの作品（ファイル名に `-seed.` が入る）と建物の GLB（`/media/museum/`）は静的ファイルにあるので、Worker が静的ファイルから取って返します。
  - 静的ファイルから取得した応答は JavaScript のストリームのまま返し、大きな GLB の Content-Length を維持します。
  - 写真の縮小と GLB の生成は Durable Object 内で実行します。
- **家は開いた人ごとに 1 つ** で、家ごとに Durable Object が 1 つです（下の「体験用の家」）。
- SQL は同期で動き、その間にほかの要求は割り込みません。そのため backend の家全体のロックは要りません。まとめて書く処理は Durable Object の `transactionSync`で 1 つのトランザクションにしています。
- R2（Cloudflare のファイル置き場）はカードの登録が要るので使っていません。

## 体験用の家（開いた人ごとに家を分ける）

テストでいろいろな人に触ってもらうため、ログインの代わりに、開いた人ごとに家を分けています（`cloudflare/worker/index.js`）。

- 初めて開いた人には、ランダムな家の番号（32 桁の 16 進数）を付けて、Cookie `memoria_house` に入れます（1 年）。番号ごとに Durable Object が 1 つです（名前は `house-<番号>`）。
- 新しい家は、サンプルの作品 33 点が入った状態から始まります。ほかの人の操作（作品の削除・模様替え・誕生日の変更など）や上げた写真は、ほかの家には出ません。
- 番号は画面の HTML を返すときに付けます（`wrangler.toml` の `run_worker_first`。JS・CSS・家具などの静的ファイルは Worker を通らない）。そのあとの API は、その Cookie の家に行きます。
- **`/house`**：この家のリンク（`/?house=<番号>`）と「新しい家にする」の画面です。アプリの画面からはリンクしていないので、レビューをお願いするときに URL を伝えてください。
- **`?house=<番号>`** で開くと、その家に切り替わります（ほかの端末へ引き継ぐ・人に見せる）。**`?house=new`** で新しい家になります。
- 番号を知っている人は、その家を見ることも書き換えることもできます。ログインの代わりにはなりません。
- Cookie を消したり、別のブラウザで開いたりすると、別の家になります（前の家は残っているので、リンクがあれば戻れる）。
- 前の、みんなで 1 つの家（Durable Object `main`）は、もう使っていません（データは残っています）。
- スクリプトから API を呼ぶときは、まず `/` を開いて `Set-Cookie` の `memoria_house` をもらい、それを `Cookie` に付けて呼びます。付けないと、呼ぶたびに新しい家になります。

## コードの置き場所

- `backend/api/` が PostgreSQL と Durable Object の HTTP API を提供します。配置の検証は `backend/home/`、写真・GLB の処理は `backend/media/` にあります。
- `cloudflare/worker/index.js` は家ごとの Durable Object を選び、WebAssembly と SQLite を接続します。`backend/cmd/worker/` が Go の HTTP ハンドラーを呼び出します。
- `cloudflare/worker/schema.sql` と `v2.sql` が SQLite の表を用意します。既存の家に表の変更が必要なときは、SQLite と PostgreSQL の両方で移行を用意します。
- `backend/cmd/prep/` は Web、家具・建物の GLB、サンプルの写真を `cloudflare/public/` に集め、モデル URL とサンプルの情報を `cloudflare/generated/` に書き出します。

## 手元で動かす

Go 1.26 以降と Node.js 22 を使います。

```sh
cd cloudflare
npm install
npm run build      # web をビルドして、public/ と generated/ を作る
npm run dev        # http://localhost:8787 (wrangler dev。Durable Object とその SQLite も手元で動く)
```

- 手元のデータは `cloudflare/.wrangler/` に入ります。消すと最初からやり直せます。
- AI のメモの下書きを試すときは、`cloudflare/.dev.vars` に `GEMINI_API_KEY=...` を書きます（git に入れない）。

## 公開する（テスト環境）

1. `npx wrangler login` で、自分の Cloudflare のアカウントに入ります（ブラウザが開きます）。
2. `npm run build && npm run deploy` で公開します。
   - `https://memoria-try.<アカウントのサブドメイン>.workers.dev` のような URL が出ます。
   - アカウントに workers.dev のサブドメインがまだ無いと、wrangler が自動で付けようとして、名前が使われていれば止まります。ダッシュボードの Workers の最初の画面で登録してから、もう一度公開します。
   - 今のテスト環境：<https://memoria-try.tka-2610.workers.dev>
   - サブドメインを付けた直後は、証明書ができるまで数分 HTTPS につながりません。
3. AI のメモの下書きを使うなら、`npx wrangler secret put GEMINI_API_KEY` でキーを入れます。

### CI/CD（GitHub Actions）

`.github/workflows/ci.yml` が、PR と main への push のたびに動きます。

PR では PostgreSQL を使う Go テスト、Web のビルドと配置テスト、Wrangler のローカル動作確認を実行します。Worker のビルドは `worker/build.sh` が `GOOS=js GOARCH=wasm` で行います。Wrangler の `deploy --dry-run` で配布物を作成できます。

main の自動公開は CI のチェックが成功してから実行します。公開にはリポジトリの Secret `CLOUDFLARE_API_TOKEN` を使います。自動公開を止めるときは、リポジトリの Actions 変数 `CLOUDFLARE_AUTO_DEPLOY` を `false` にします。

### 公開したあとの確かめ方

- スクリプトから API を呼ぶときは、`User-Agent` を付けてください。Python の `urllib` の既定の名前（`Python-urllib/…`）は、Cloudflare に機械からのアクセスとして止められます（403、本文は `error code: 1010`）。ブラウザからは関係ありません。
- `npx wrangler tail memoria-try --format json` で、要求ごとの CPU 時間と結果（`ok`・`exceededCpu`・`exceededMemory` など）が見られます。写真処理の CPU 時間は実際の画像とデプロイしたビルドで確認します。

## 無料プランの制限と、backend との違い

- **おもいでの動画は 95 MB まで**：Cloudflare が受け取れる送信の大きさが 100 MB までのためです（backend は 100 MB）。
- デプロイ前に、利用プランの [Workers の制限](https://developers.cloudflare.com/workers/platform/limits/) と [Durable Objects の制限](https://developers.cloudflare.com/durable-objects/platform/limits/) を確認してください。
- **日付**：「今日」は日本時間で決めます（backend はサーバーの PC の時計）。
- **起動時の処理**：Durable Object が起きてから最初の要求のときに、表の用意・おへやの用意・整理（reconcile）・サンプルの登録をします。
  - backend の額縁の作り直し・寸法の後埋め・孤児ファイルの掃除はしません。作品はどれも今の額縁で作り、登録のときに測り、ファイルは行と同じ DB にあるためです。
- **前の配置**：Cloudflare には前の 1 つだけの配置（`home_layout`）が無いので、初めての起動では、今の年齢の 1 階を初期配置で作ります。
