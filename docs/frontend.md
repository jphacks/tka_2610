# Web（フロントエンド）の構成

> [!NOTE]
> `web/` を初めて触る人向けに、どこに何があるかと、変更するときの決まりをまとめています。

## 全体の考え方

- **処理は Go、Web は表示だけ。** 日付の整形（`date_long` など）、画像のサムネイル、背景色（`tint`）、作品を置く世界座標、飾れる数などは、すべて API が計算して返します。家具と作品をどこに置くか（配置 JSON）も、検証と保存は Go がします。家の部屋の形（部屋の中心・大きさ・出入口・建物の GLB。今はリビングだけで出入口なし）も、Go の `backend/home/geometry.go` の部屋の範囲と `backend/home/views.go` の `HouseView` を `/api/museum` の `house` で受け取り、Web には数値を書きません。Web 側で計算を足したくなったら、まず `backend/` に置けないかを考えてください。
  例外は ⑫ 模様替えの「置けるかどうか」の判定です。ドラッグ中に緑・赤をすぐ出すために、Go の `backend/home/geometry.go` と同じ計算（置けるかどうか・作品の大きさ・縁への寄せ方・部屋ごとの範囲と出入口の前）を `three/scenes/home/placement.ts` にも持っています（保存のときは Go がもう一度検証します）。同じ計算かどうかは `npm run check:placement` で確かめます（下の「確認」）。
- **見た目とコードは隣に置く。** 1 つの部品や画面でだけ使う CSS は、その `.tsx` と同じ名前の `.css` に書きます（`NavBar.tsx` と `NavBar.css`）。2 か所以上で使うものだけを `styles/` に置きます。
- **スタイルは普通の CSS です。** Tailwind CSS は使っていません。色やフォントは CSS 変数（`styles/tokens.css`）でまとめています。
- **主なライブラリ：** React 19、React Router（画面の切り替え）、TanStack Query（API の取得とキャッシュ）、three.js（3D。React からは `@react-three/fiber` と `@react-three/drei` 経由で使う）。

## どこを触ればいい？

| やりたいこと | 触るファイル |
|---|---|
| ある画面の見た目や中身を変える | `pages/画面名.tsx` と `pages/画面名.css` |
| ある部品（上部のバー、下部タブなど）を変える | `components/部品名.tsx` と `components/部品名.css` |
| 色やフォントを変える | `styles/tokens.css` |
| ボタンの見た目を変える | `styles/buttons.css` |
| 画面を足す | `pages/` にファイルを作り、`App.tsx` に `Route` を 1 行足す（下の「よくある変更」） |
| API の項目を画面で使う | Go の DTO → `api/types.ts` → 画面 |
| 3D のカメラの位置や動きを変える | `three/scenes/〇〇Scene.tsx` |
| 3D の照明や背景色を変える | `three/scenes/Stage.tsx`（⑪ 鑑賞モード は `three/scenes/walk/lighting.tsx`） |
| ⑪ 鑑賞モード の歩き方・はじめの位置・照明の数値 | `three/scenes/walk/stagePreset.ts` の `HOME_STAGE`（詳しくは [walk.md](walk.md)） |
| 3D で家具と作品をどう置くか | `three/scenes/home/HomeObjects.tsx`（置き場所そのものは配置 JSON（DB の `home_layout`）で、⑫ 模様替えで変えると `PUT /api/home/layout` で保存される） |
| 家の建物（部屋ごとの GLB）をどう並べるか | `three/scenes/home/HouseShells.tsx`。部屋の位置・大きさは `house.rooms`（Go の `home.HouseView`）なので、部屋そのものを変えるときは `backend/home/geometry.go` を変える |
| 家全体の範囲・カメラに家を収める距離・出入口のある壁の向き（今は出入口が無いので空） | `three/scenes/home/house.ts`（three.js を使わない小さな関数） |
| 置けるかどうかの決まり（壁との間隔・重なり・出入口の前・面の区切り方・作品の大きさ） | Go の `backend/home/geometry.go` と、同じ計算の `three/scenes/home/placement.ts`。**必ず両方を合わせて変え、`npm run check:placement` で確かめる**（下の「模様替えの仕組み」） |
| ⑫ 模様替えの操作（部屋の切り替え・選ぶ・ドラッグ・回す・消す・元に戻す・自動保存・追加とテーマのシート） | 下書きと保存・部屋の切り替えは `pages/HomeEdit.tsx`、3D とドラッグ・選んだ部屋へのカメラは `three/scenes/HomeEditScene.tsx` |
| 壁紙・床材（テーマ）の見え方 | `three/scenes/home/theme.ts`（テーマの一覧とテクスチャは `backend/static/home/catalog.json` の `themes`・`materials`。内装セットの画像は `backend/static/home/textures/finish-pack/`。確かめるのは `npm run check:theme`） |
| 手前の壁のカット（ドールハウスの見せ方。部屋が 2 つ以上あるときは部屋どうしの間の壁も） | `three/scenes/home/cutaway.ts`（手前の 2 面を選ぶ `facingSides` と、隠す `applyCutaway`）。カメラに合わせて毎フレーム当てるのは `three/scenes/home/HouseShells.tsx` |
| 画面遷移のアニメーションを変える | `nav.ts` と `nav.css` |
| iPhone のアプリ（`capture/`）とのやりとり（③ の「3D 生成で追加」） | `native/bridge.ts`（取り決めは先頭のコメントと `capture/docs/web-bridge.md`）。開発の偽の橋渡しは `native/fakeBridge.ts` |

## 読む順番

初めて読むときは、この順に開くと全体がつかめます。

1. `src/main.tsx`：起動するだけのファイル。全体のスタイルを読み込み、`App` を描画します。
2. `src/App.tsx`：URL と画面の対応表です。どの URL でどの画面が出るかが 1 か所にまとまっています。
3. `src/pages/Room.tsx`：おへやの画面。API からデータを取り（`api/`）、共通部品（`components/`）と 3D（`three/`）を並べる、という画面の基本の形が分かります。

## ディレクトリ

```
web/
├── index.html          フォントの読み込み、/api/ages の先読み
├── vite.config.ts      開発サーバーの設定（/api・/media・/home-assets を 8080 番の Go に中継）
├── tsconfig.check.json npm run check:placement 用（placement.ts だけを node_modules/.cache/placement-check/ に出力する）
├── scripts/
│   └── check-placement.mjs  置けるかどうかの判定を、Go と同じ総当たり表で照合する（npm run check:placement）
└── src/
    ├── main.tsx        起動（全体のスタイルを読み込み、App を描画する）
    ├── App.tsx / .css  画面の一覧（URL → 画面）と、全画面共通の部品。.app はアプリの外枠
    ├── nav.ts / .css   画面遷移のアニメーション（useNav）
    ├── icons.tsx       アイコン（SVG）
    ├── native/         iPhone のアプリ（capture/）との橋渡し。window.MemoriaNative に触るのは bridge.ts だけ
    ├── api/            サーバー（Go）とのやりとり。入口は api/index.ts
    ├── pages/          画面（1 画面 1 ファイル。見た目があれば同じ名前の .css）
    ├── components/     共通部品（1 部品 1 ファイル。見た目があれば同じ名前の .css）。入口は components/index.ts
    ├── three/          3D 表示。入口は three/index.tsx
    │   └── scenes/     three.js を使う重いコード（遅延読み込み。画面から直接 import しない）
    └── styles/         2 か所以上で使うスタイル。入口は styles/index.css
```

画面から読み込むときは、フォルダの入口を使います。

```ts
import { useMuseum } from '../api'
import { NavBar, Screen } from '../components'
import { HomeScene, StageShell } from '../three'
```

## 画面（`pages/`）

番号はデザイン案の番号です（⑪ と ⑫ はデザイン案のあとに足した画面）。①ログインは未実装です。

| 番号 | 画面 | URL | ファイル | 開き方 |
|---|---|---|---|---|
| ② | ホーム（「すべて」と年齢のチップ、作品を飾った建物） | `/home`（`?age=all` または `?age=年齢`） | `Home.tsx` / `.css` | タブ |
| ②' | おへや（画面いっぱいの 3D のおへや。はじめはリビングの中の近景で、引けば家全体。ドラッグで見回し、放っておくとゆっくり回る。上部のおへやの名前を押すと、年齢・階の一覧から別のおへやへ直接移動できる） | `/rooms/:roomId` | `Room.tsx` / `.css` | push（② の建物の階・「1かい」などのボタン） |
| ③ | 作品を追加（iPhone のアプリの中では、上に「3D 生成で追加」） | `/add` | `AddArtwork.tsx` / `.css` | モーダル |
| ④ | 3D プレビュー | `/artworks/:id/preview` | `ArtworkPreview.tsx` / `.css` | モーダル |
| ⑤ | おうちの中 | `/museum`（`?focus=作品ID` / `?room=部屋ID`） | `MuseumView.tsx` / `.css` | push |
| ⑥ | 作品の詳細（上は触って回せる・拡大できる作品の 3D（`ArtworkViewerScene`）。下に「おもいで」：写真・動画・声の記録） | `/artworks/:id` | `ArtworkDetail.tsx` / `.css` | push |
| ⑦ | memoria（制作日から選んだ過去の作品、当時のおもいでの写真・声を振り返る） | `/map` | `MapView.tsx` / `.css` | タブ |
| ⑦' | 期間をえらんで振り返るシアター（えらんだ期間の作品を全部、手描きの町が回る丸い大地の上で古い順に。作品の左右に写真・動画の写真立て、上にメモが浮かぶ。この端末の音源を BGM にできる） | `/map/theater`（`?from=YYYY-MM-DD&to=YYYY-MM-DD`・`?drawing=1`・`?digest=種` で年齢ごとに 2 点ずつのダイジェスト） | `DigestTheater.tsx` / `.css`（再生の時計と音合わせは `theaterPlayback.ts`、BGM と設定の記憶は `theaterMusic.ts`） | push（⑦ の「期間をえらんで振り返る」から） |
| ⑧ | 作品一覧（いちばん上はアルバムの棚（`AlbumShelf`）：「新しく作る」・お気に入り・作ったアルバムを横に並べ、押すとアルバムの画面へ。見出し「アルバム」の横の矢印（見出しごと押せる）で棚をたたむ・開く（この端末の localStorage `collection.albums-folded` に覚える。たたんでいても、作品を持ち上げている間は開く）。作品を長押しすると持ち上がり、棚のアルバムへ運んで離すと、そのアルバムに入る（運んでいる間、棚はナビゲーションバーの下に貼りつき、左右の端に寄せると横に流れる。「新しく作る」に離すと、名前を入れて作ると同時に入れる。`AlbumDrag.tsx` / `.css`）。アルバムは初期状態ではたたみ、開閉をこの端末に覚える。その下の「絞り込み」を開くと、種類・年・月を選べる。閉じても選択中の条件は表示する。はじめは「すべて」で、全部の作品を見出し無しで 2 列。「2列」「3列」で切り替えられ、`?view=compact` に保持する。その左の「↓ 新しい順」を押すと「↑ 古い順」になり、作成日の古い順に並ぶ（年と月の並びも同じ向き。`?order=old` に保持し、並べ替えはサーバーの `sort=made_asc` で行う）。作品全体を切り取らずに表示し、お気に入り・飾っている印・おもいでの種類ごとの件数を付ける。年を選ぶと、その年の作品を月ごとの見出しで区切って出し、月のダイヤルが現れる（横にスクロールして真ん中の枠に止まった月を選ぶ。押してもよい。`Collection.tsx` の `MonthScroller`）。月を選ぶとその月だけ。並びの上に、見ている範囲と点数。作品の下に作ったときの年齢「5さい 4か月」） | `/collection`（`?category=種類`・`?month=2026`（その年）・`?month=2026-10`（その月）・`?order=old`（古い順）。省くか、その種類の作品が無い年・月ならすべて） | `Collection.tsx` / `.css` | タブ |
| ⑧' | アルバム（入っている作品を作品一覧と同じ 2 列で。「作品を選ぶ」のシートで全部の作品にチェックを付け外しして、「完了」でまとめて入れる・外す。右上の「⋯」で名前を変える・削除。お気に入り（`favorites`）は名前の変更と削除が無く、入れる・外すとハートが付く・外れる） | `/collection/albums/:id`（`:id` は UUID か `favorites`） | `AlbumView.tsx` / `.css` | push（⑧ の棚から） |
| ⑨ | 作品を編集 | `/artworks/:id/edit` | `EditArtwork.tsx` | モーダル |
| ⑩ | マイページ | `/settings` | `Settings.tsx` / `.css` | タブ |
| ⑪ | 鑑賞モード（家の中を一人称で歩く。PC はキーボードとマウス、スマホはタッチ） | `/museum/walk`（`?room=おへやID`） | `MuseumWalk.tsx` / `.css` | push（②' の「歩く」、⑤ の「⋯」、⑫ の「鑑賞モードへ」から） |
| ⑫ | 模様替え（家具と作品を動かす・回す・消す・足す、壁の家具と壁に掛けた額縁を上げ下げする、テーマを選ぶ） | `/home/edit`（`?room=おへやID`） | `HomeEdit.tsx` / `.css` | push（②' の「模様替え」、⑤ の「⋯」から） |

- 「開き方」は画面遷移アニメーションの種類です（後述の「画面遷移」）。
- 各ファイルの先頭に、番号・URL・開き方を書いています。
- `.css` がない画面は、共通のスタイル（`styles/`）と部品だけでできています。
- 「すべて」（`/home?age=all`）は、全年齢の作品を飾る建物です。最初は下の階から自動で飾り、家具を足しても置けないときだけ次の階を作ります。その後は `all_home_layout` の保存済み配置を使い、新作だけ空きへ足します。ホームの「… → 模様替え」か `/rooms/all/:floor` の「模様替え」から `/home/edit?all_floor=番号` を開き、壁紙・床・家具・作品の配置を変えられます。保存先は `PUT /api/ages/all/{floor}/layout`、作品の再追加は `POST /api/ages/all/{floor}/artworks/{id}`。年齢別のおへやの配置・展示状態とは独立し、作品の候補も「すべて」の各階に飾られていないものを使います。外した作品は自動で戻らず、「追加 → 作品」で飾り直せます。作品がなくても1階の内装を設定できます。`GET /api/ages/all` は建物、`GET /api/ages/all/{floor}` はその階（0 が1階）を返し、`/museum/walk?all_floor=番号` も同じ保存済み配置で歩けます。
- ② は、上部のコンパクトなバーに館名とアバター（⑩ へ）、その下に年齢のチップ（`/api/ages` の `ages`。選んだ年齢は `?age=` に入れ、URL を置き換えて切り替える。選択色はすぐ更新し、取得中は前のおへやを残す。待ち時間が 250ms を超える場合は読み込みを案内し、取得に失敗したら再読み込みできる。はじめは今の年齢、そこに作品が無ければ作品のあるいちばん大きい年齢）、積み上げの 3D（`StackScene`。`/api/ages/{age}`）を並べます。3D の階を押すと ②' へ入ります（3D の上に文字は出さない）。おへやが 2 つ以上のときは建物の下に「2かい」「1かい」のボタンが出ます。「おへやを足す」（おへやの無い年齢では「おへやをつくる」）は `POST /api/ages/{age}/rooms` です。ホーム上部の「…」には「模様替え」と「おへやを削除」があります。「模様替え」は選んでいる年齢のおへやを選択して `/home/edit?room=<id>` へ直接進めます。「おへやを削除」で削除可能なおへやだけを表示し、対象を選んで確認したあと `DELETE /api/rooms/{id}` で消します。削除できるのは作品を飾っていない最上階だけです。対象がない場合は「削除できるおへやはありません」と表示します。3D は画面の残りの高さを使って伸び縮みします（`.home-screen` を縦の flex にする）。階数によって 3D の枠を広げず、階のボタンは枠の下端に重ねて表示します。カメラは枠の幅と高さが変わった場合も距離を測り直します。生年月日が未設定のときは、⑩ への案内を出します。作品の追加は下部タブの「＋」です。
- ②' は画面いっぱいの 3D のおへや（`HomeScene`）です。はじめはリビングの中の近景（中央にローテーブル、奥に棚）で、ピンチやホイールで引けば家全体まで見えます。3D の上に浮かぶ UI は 2 段だけで、上に戻る（② の `?age=` へ）とおへやの名前、下（`.room-dock`）に飾っている数と、丸いボタンの「歩く」（⑪）・「模様替え」（⑫）があります。どちらもこのおへやを `?room=` で渡します。作品をタップすると ⑥ へ進みます（家具や床のタップは何もしない）。
- ⑪ 鑑賞モードと ⑫ 模様替えは、PC でもほかの画面と同じスマホの枠の中で動きます（ウィンドウいっぱいには広げない）。⑫ の右上の「鑑賞モードへ」は、PC でもスマホでも出します（⑪ はスマホではタッチで歩く。[walk.md](walk.md) の「スマホ（タッチ）」）。
- ⑤ ⑪ ⑫ の `?room=` はおへやの id です（`useMuseum({ roomId })` で `/api/museum?room=` を取る）。省くとサーバーが選ぶおへや（今の年齢のいちばん下の階）です。⑥ と ④ からの「おうちで見る」は、その作品のおへや（`room_id`）を付けて ⑤ へ進みます。⑫ の「追加→作品」には、そのおへやの年齢の作品だけが出ます。
- ⑦' シアターは、PC でもほかの画面と同じスマホの枠の中で流し（大きく見たいときは操作列の「全画面」ボタン）、下部タブは出しません。はじめの画面はポスター（`TheaterPoster`）で、後ろで大地がゆっくりゆれ（`TheaterScene` の `attract`）、下に大きなタイトル・作品の数と長さ・期間のチップ・再生ボタンだけを出します。期間のチップは「これまで」「ダイジェスト」「年齢」の順です。年齢は 1 つのボタンにまとめ、押すとボタンの上に年齢のメニュー（`AgeMenu`。枠の中のポスターでも切れないように `.app` の上に重ねる）が開き、えらぶとボタンがその年齢（「4さい」）になります。「ダイジェスト」は年齢ごとにランダムで 2 点ずつを古い順に流し（えらぶのは Go。URL の `?digest=` の種が同じなら同じ作品）、作品の数の下の「ほかの作品にする」かチップをもう一度押すとえらび直します（枠の中のポスターでは、チップをもう一度押す）。ほかの期間をえらぶと、ダイジェストは外れます。日付・速さ・音楽は「設定」のシート（`SetupPanel`。見出し・スクロールする中身・下のボタンの 3 段で、ボタンが中身に重ならない）で変えます。再生中の作品の名前は、カードではなく映像の上に直接出す字幕（`.theater-subtitle`）で、作品が着いてから去る少し前まで出て、操作が薄くなっても残ります。読み込み中・おもいでの音の知らせは上のタイトルの下に出します。下の再生の操作列（と中の再生ボタン）だけは、本物の Liquid Glass です。要素に `data-liquid="clear"`（すきとおったガラス）か `"tint"`（色付き）を付けると、`three/scenes/theater/liquidGlass.ts` が毎フレームその位置・大きさ・角の丸み・見えている濃さ（親の opacity も掛ける）を読み、3D の仕上げの最後（`DioramaPost` の `afterOutput`。色の仕上げのあと）で、要素の形の中の 3D の絵を屈折させて描きます（ふちほど外側の景色を引き込むレンズ・色のにじみ・うっすら曇り・左上からの光のふち・下の内側の陰）。CSS の `backdrop-filter` は曲げられず、SVG のフィルターは Chrome でしか動かないので、自分で描いている 3D の絵を曲げる作りにしています（iPhone の Safari でも同じに見える）。曲がるのは 3D の絵だけです。止めているときは、操作列の位置や濃さが変わったら描き直します。3D がまだ出ていないとき・戻った直後の絵を重ねているときは、ほかの部品と同じすりガラス（`.glass`）のままです（`.theater-root.is-liquid` が無いとき。`DigestTheater.css` の末尾）。ほかの浮かぶ部品（上の丸いボタン・タイトル・知らせ・ポスター）は、ふつうのすりガラスと色です（`TabBar.tsx` の memoria タブは `/map` だけ）。3D は `TheaterScene`（`three/scenes/theater/`）。場面の時刻はすべて Go（`GET /api/recollections/theater`）が決め、画面は再生位置の時刻 1 本だけを持ちます。3D（大地の角度・写真立て）も音（BGM・動画・声）も、その時刻から求めるので、止める・シーク・前後の作品へ飛んでもずれません。前後の作品へ飛ぶ（操作列の「前の作品」「次の作品」・← →）と、飛んだ先の作品が着いた時刻 `arrive_ms`（シークバーの目盛りと同じ位置）に出ます（`timeline.ts` の `jumpTimeAt`。次は、まだ着いていない最初の作品で、滞在中なら次の作品、流れている途中なら向かっている作品。前は、滞在を終えた最後の作品で、最初の作品の滞在中なら頭出し。時刻は画面の state ではなく時計そのものから読むので、続けて押しても 1 つずつ進む）。「次の作品」は最後の作品が着いたあとだけ、「前の作品」は最初の作品が着く前だけ押せません。大地は作品ごとに止まらず、時刻からなめらかな曲線（`timeline.ts` の `globeAngleAt`。作品の滞在 `hold_ms` の間は一定のゆっくりした速さ、あいだは少し速く、速さはつながっている）で回り続けます。止まるのは最初と最後だけです。作品は前の作品・次の 2 つまで置き、見えない所の作品は描きません。BGM が鳴っているあいだは BGM の進みで時計を進めます。作品の 3D を読み込み中は、作品が着いた時刻で待ちます（このときだけ大地が止まる。BGM は止めずに流し、曲の位置をその分ずらす）。動きを減らす設定では、流さずに作品ごとに切り替えます。作品を押すと、押した所から拡大するように詳細が開きます（`nav.zoom`）。離れる直前の 3D の 1 コマを `createImageBitmap` で写して（`TheaterScene` の `captureRef`。仕上げのあとの優先度 2 の `useFrame` で写す。`toDataURL` の JPEG は CPU で圧縮するので押してから止まる）メモリに置き、戻ってきたときは最初の描画からその絵を 3D の上に重ねて、舞台といまの作品の 3D が出たら 0.4 秒で薄くして消します（`.theater-freeze`。戻る遷移の間も、3D を作り直している間も、画面がからっぽにならない）。再生を始めたあとに作品を押して詳細へ行くと、押したときの位置（1× での時刻）を sessionStorage に覚え、戻る操作（`POP`）で戻ってきたときだけ、その位置から再生を続けます（止めていたときも再生します。同じ期間のときだけ。メニューから開き直したときは最初から）。動画はいつも音を消して流します（映像だけ）。声の録音は設定の「声の録音も流す」がオンのときだけ流し、鳴っているあいだは BGM を小さくします。メモは 3D の中に描かず、作品の上の位置を画面の座標にして DOM の紙片を動かします（`memoAnchor`）。BGM の音源はサーバーへ送らず、IndexedDB に覚えます。
- ⑥ の上は作品のモデルの 3D（`three/scenes/ArtworkViewer.tsx`）です。開いたらすぐ置き、読めるまでは写真も出しません（読めなければ写真）。自動では回しません。ドラッグで回し（タッチも縦横どちらでも回す。3D の上をなぞっても画面はスクロールしない。`touch-action: none`）、3D の上にカーソルがあるときのホイールと、3D の上の 2 本指のピンチだけで拡大します（画面のスクロールは 3D の外をなぞる）。拡大中は「元の大きさ」とダブルクリックで戻せます。右下の「3D／写真」で写真に切り替えられます。戻るときは、3D を出しているあいだは一覧のサムネイルとつながず、画面ごと動かします。
- ⑦ memoria は、上から「今日の作品」（同じころの作品を含む）、「これまでの作品」の3Dダイジェスト、「音声が残ってる作品」、「作品にまつわる動画」の順です。「今日の作品」は `ArtworkViewerScene` で3Dをコンパクトに表示し、読めなければ作品画像を表示します。作品の表示部分（おもいで写真を含む）は詳細へのリンクで、タップ・クリック・Enterでその作品の詳細を開き、再生中の声を止めます。作品名・説明文は出しません。日付の横の細い枠線の再生ボタンを押すと既存の `DigestPlayer` を3D表示で開き、全期間から選んだ最大8作品を自動再生します（`GET /api/recollections/digest?scope=all`）。作品を読み込んでからAPIの表示時間に従って次へ進み、一時停止・再生・前後の切り替えに対応します。3D再生時はスマホ画面全体に舞台を広げ、進み具合・閉じる・再生操作を安全領域の内側に重ねます（`is-immersive`）。作品名と説明文は出しません。日付・作品・動画の選択はGo（`backend/api/recollections.go`、`GET /api/recollections`）で行います。音声は最大6作品、動画は新しい作品から最大6件。動画は `videos[]` に作品と動画のおもいでを返し、一覧では動画の最初のコマだけを表示し（サムネイルがあればそれを使う）、作品名・ひとこと・再生ボタンは出しません。押すと紐づく作品の詳細へ進み、再生中の声を止めます。声は押すまで再生せず、別の声を再生したら前の声を止め、画面を離れたときも止めます。「音声が残ってる作品」と「作品にまつわる動画」は、作品一覧のアルバムの棚と同じように見出しの矢印でたためます（最初は開いていて、たたんだかはこの端末の localStorage に覚える。たたむと、その中で鳴っている声を止める）。「これまでの作品」は `DigestTheater` を `embedded` の190pxの枠に収め、再生・設定時にアプリ全体へ広げます（`GET /api/recollections/theater`）。サンプル「ことりのおうち」はmemoriaの表示対象から外し、作品一覧・おへやには残しています。
- タブ名と画面上部の名前は「作品一覧」「memoria」「マイページ」で統一しています。ホームのタブ名は「ホーム」、画面上部は設定済みの館名です。4画面とも大きなタイトルを使わずコンパクトなバーに揃えています。作品一覧とmemoriaの上部には操作アイコンを置かず、作品の追加は下部タブの「＋」を使います。
- ⑩ のプロフィールのシートで、子どもの生年月日（`child_birthday`）を変えられます。変えると、サーバーが作品を年齢のおへやへ置き直します。
- ③ は、iPhone のアプリ（`capture/`。memoria を WKWebView で開く）の中で開いたときだけ、フォームの上に「3D 生成で追加」を出します（`native/bridge.ts` の `nativeCapture()` が null でないとき。画面を開いたときに 1 回読む）。押すと `CaptureSheet` で立体 / 平面と大きさを選び、`startCapture` でアプリの撮影画面へ進みます。「これで登録」で返ってきた写真は、`ArtworkForm` の `seed`（写真を選んだときと同じ `choosePhoto` を通る）でフォームに入り、種類は平面なら絵画、立体なら工作になります（入力した文字はそのまま。あとで写真や種類を変えてもよい）。「やめる」なら何もしません。うまくいかなかったときは、アプリが返した文言をトーストに出します。画面を開いたときに `pendingCapture` で渡しそびれた結果（撮影中に Web の画面が読み込み直されたとき）を確かめ、あればフォームに入れます。登録に成功したら `artworkCreated` で撮影の番号と作品の id・タイトルをアプリに知らせます（届かなくてもプレビューへは進む）。⑩ も、アプリの中でだけ「撮影データ（開発用）」の行（`openSessions`。アプリの撮影データの画面を開く）を出します。橋渡しが無いブラウザでは、③ も ⑩ も今までとまったく同じです。
- 開発のときは、URL に `?fakeNative=1` を付けると偽の橋渡し（`native/fakeBridge.ts`）で同じ流れをブラウザで試せます（`=cancel` でやめた返事、`=pending` で渡しそびれた結果あり、`=error` でエラー、`=0` で戻す。付けた値はそのタブの sessionStorage に覚える）。`import.meta.env.DEV` のときだけ動くので、本番のビルドには入りません。

## 共通部品（`components/`）

画面からは `import { NavBar, Screen } from '../components'` のように、入口の `components/index.ts` から読み込みます。

| ファイル | 部品 | 内容 |
|---|---|---|
| `Screen.tsx` / `.css` | `Screen` | 各画面の外枠（縦にスクロールする領域）。下部タブのある画面は `tabbar` を付ける |
| `NavBar.tsx` / `.css` | `NavBar` | 上部のバー。`large` で大きなタイトルを出し、スクロールすると小さくなる |
| `MiniatureDigest.tsx` / `.css` | `MiniatureDigest` | memoria内に埋め込む3Dダイジェスト。再生・停止・次送り・音声・写真の操作。3Dの読み込みは `../three` から |
| `TabBar.tsx` / `.css` | `TabBar` | 下部タブと「＋」ボタン。`App.tsx` に 1 つだけ置き、タブの画面でだけ表示される |
| `TLink.tsx` | `TLink` | 遷移アニメーション付きのリンク |
| `GlassButton.tsx` / `.css` | `GlassButton` | 丸いガラスのボタン。3D や画像の上でだけ使う |
| `ActionMenu.tsx` / `.css` | `ActionMenu` | 「⋯」から開くメニュー |
| `Sheet.tsx` / `.css` | `Sheet` | 下から出るシート。つまみを下にドラッグすると閉じる |
| `Segmented.tsx` / `.css` | `Segmented` | 切り替えボタン（作品の種類など） |
| `Toast.tsx` / `.css` | `ToastProvider` / `useToast` | 上から降りてくるお知らせ |
| `Img.tsx` | `Img` | 画像。読み込みまでは API の `tint` を背景に敷く。見た目（`.thumb`）は `styles/common.css` |
| `ArtworkThumb.tsx` / `.css` | `ArtworkThumb` / `ThumbSkeletons` | 作品のサムネイルと、読み込み中の仮表示。`gallery` は作品一覧向けの全体画像・お気に入り・展示中・おもいでの表示。`meta="age"` で、日付の代わりに作ったときの年齢（`age_month_label`。誕生日が無ければ日付）を出す（⑧）。`onSelect` を渡すと、詳細へのリンクではなく押すとそれを呼ぶボタンになる（⑫ の「追加」のシート）。さらに `selected` を渡すと選ぶボタンになり、右上の丸にチェックを付ける（⑧' の「作品を選ぶ」）。リンクには `data-artwork-id` を付ける（⑧ の長押しで運ぶとき、どの作品かを見分ける） |
| `AlbumNameSheet.tsx` | `AlbumNameSheet` | アルバムの名前を入れるシート（⑧ の「新しく作る」・⑧' の「名前を変える」） |
| `AlbumSheet.tsx` / `.css` | `AlbumSheet` | ⑥ の「⋯」→「アルバムに入れる」のシート。アルバムを押すたびにその作品を入れる・外す（すぐ保存）。下の「新しいアルバムを作る」で、名前を入れて作ると同時にその作品を入れる |
| `Loading.tsx` / `.css` | `Spinner` / `Busy` / `StageFallback` | 読み込み中の表示 |
| `ArtworkForm.tsx` / `.css` | `ArtworkForm` | 作品の登録・編集フォーム（③と⑨で共通）。`seed`（写真と種類）を渡すと、写真を選んだときと同じように入る（③ の「3D 生成で追加」。同じ写真と種類をもう一度渡しても入れ直さない） |
| `CaptureSheet.tsx` / `.css` | `CaptureSheet` | ③ の「3D 生成で追加」のシート。立体 / 平面（`Segmented`）、平面は紙の大きさ（アプリが教える一覧と「わからない」）、立体は高さ（cm・任意。アプリが教える範囲の外なら注意）を選び、「撮影をはじめる」で呼び出し側に渡す |
| `MemorySection.tsx` / `.css` | `MemorySection` | ⑥ の「おもいで」。写真と動画は 3 列のタイル（動画は最初のコマと長さ）、声はリストの行（その場で再生）。「＋ 追加」のシートから写真・動画・音声ファイルを選ぶ（1 つずつ順に送り、進み具合を出す）・声を録音する。スマホなど指で操作する端末（`pointer: coarse`）では「写真をとる」「動画をとる」も出し、その場でカメラを開く（`capture="environment"` の入力。PC では効かないので出さない）。「⋯」でひとことを変える・消す |
| `MemoryViewer.tsx` / `.css` | `MemoryViewer` | おもいでの写真と動画を画面いっぱいで見る（左右の送り・なぞる・← →・Esc）。この端末で再生できない動画は、ダウンロードのリンクを出す。シートを上に重ねるため z-index は 40 |
| `VoiceRecorder.tsx` / `.css` | `VoiceRecorder` | 声を録音するシート（`MediaRecorder`。`audio/mp4` を優先、だめなら webm・ogg。3 分まで。止めると聞き直せる）。マイクが使えない（https か localhost でない・許可しない）ときは理由を出し、音声ファイルを選ぶ方へ |
| `ErrorBoundary.tsx` | `ErrorBoundary` | 子の描画中のエラーを受け止めて、代わりの表示を出す（⑪ で 3D を読み込めなかったとき） |
| `usePresence.ts` | `usePresence` | 開閉アニメーション用。部品の中だけで使う |

## 3D（`three/`）

three.js はとても大きい（約 290 KB、gzip）ので、最初の読み込みには含めず、3D が必要になったときに別ファイルとして読み込みます。
そのため、`three/` は「画面が使う入口」と「three.js を使う重いコード（`scenes/`）」に分けています。

| ファイル | 内容 |
|---|---|
| `index.tsx` | **入口。画面はここだけを import する。** `HomeScene` などを画面ごとの遅延読み込みで渡す。ホームは API を待つ間に `warmUpStack` で表示コードを読み始める。`warmUp3D` で家の建物の GLB（部屋ごと。`shellUrlsOf`）・家具の GLB（`furnitureUrlsOf`）と 3D のコードを先読みする。模様替えの操作（`addFurniture`・`rotateObject`・`removeObject`・`namesFromSlots`・作品の実寸を引く `sizesFromSlots`）と、部屋の定義を読む関数（`houseRoomsOf`・`shellUrlsOf`・`hasHouseModel`）、⑪ の操作の種類（タッチの端末か。`isTouchDevice`）と仮想スティックの大きさ（`TOUCH_STICK_RADIUS`）は three.js を使わないので、`scenes/home/placement.ts`・`scenes/home/house.ts`・`scenes/walk/inputMode.ts` からそのまま渡している（数 KB） |
| `StageShell.tsx` / `.css` | 3D を表示する枠。3D が描画されるまで「準備しています…」を重ねる。画面遷移のアニメーション中は 3D（`children`）をまだ置かない（`nav.ts` の `useNavSettled`。下の「画面遷移」）。three.js は使わない |
| `walkPose.ts` | ⑪鑑賞モード で、歩いている位置と向きを覚えておく。詳細画面から戻ったときに続きから歩くため（three.js は使わない） |
| `scenes/index.ts` | 再エクスポート一覧。実行時の読み込みには使わず、入口が各画面のファイルを指定する（全画面をまとめて読み込まないため） |
| `scenes/Stage.tsx` | three.js のキャンバスと照明、背景色。②②'④⑤⑫ の 5 つの 3D 画面の土台（⑪ の照明は `scenes/walk/lighting.tsx`） |
| `scenes/models.tsx` | GLB を読み込んで置く部品：家の建物 1 部屋分（`MuseumModel`。壁のカットは `HouseShells` がカメラに合わせて当てるので、ふだんは `cutaway = false` で触らない（`true` にすると `cutSides` の向きを固定でカットする）。`theme`（配置 JSON の `rooms[部屋]`）と `materials`（`catalog.materials`）で壁紙と床材を変える。複製した建物は行列を固定するので、部屋の位置へは親のグループで動かす）、作品を置く（`FittedModel`。`scale` を渡すとその倍率で置き、渡さなければ範囲 `fit` に収める）、先読み（`preloadModel`）。`MuseumModel` は画面から直接使わず、`HouseShells` から使う |
| `scenes/home/HouseShells.tsx` | 家の建物を部屋ごとに置く。家の建物を描くのは、どの 3D 画面でもここだけ。`house.rooms` の部屋ごとに `MuseumModel` を 1 つ、部屋の中心（`origin`）へ動かした `SHELL_<部屋 id>` のグループに入れる。壁紙と床材は部屋ごと（`layout.rooms[部屋]`。⑫ では下書き）。隣の部屋と壁を共有するときは、共有する壁の隣の部屋に向いた面（`userData.faceRoom`）に、その部屋の壁紙を当てる（どの建物にも `faceThemes` = `layout.rooms` を渡す。今のリビングだけの家には、この面は無い）。`model_url` が null の部屋は描かない（console に 1 回だけ出す）。`cutaway` は `false`（⑪。カットに触らない）・`true`（カメラの側の 2 面。④）・`'house'`（さらに出入口のある壁をいつも。家全体を見下ろす ②'⑤⑫。今は出入口が無いので、カメラの側の 2 面だけ）。カメラの側の 2 面は、中の `CutawayFollower` が毎フレーム部屋ごとに、部屋の中心から見たカメラの位置で選び（`facingSides`。軸の近くでは 0.4 m のゆらぎ止め）、変わった部屋だけ `applyCutaway` で当て直す（② は変化があるときだけ描くので、当て直したら描き直しを頼む）。建物を読み込んだとき・テーマを当て直したとき（`MuseumModel` の `onLoaded`）は、その場で当て直す。なので、どの向きから見ても部屋の中が見える。`onReady` は描く建物が全部そろったときに 1 回だけ、`onLoaded` は部屋ごと（部屋の id つき）。`walk` を付けると、`walk_model_url` があればリビングの建物の代わりに使う。`useShells` は描く建物の一覧（⑪ がいくつそろえばよいかを数える） |
| `scenes/home/house.ts` | 部屋の定義（`house`）を扱う、three.js を使わない関数：部屋の一覧（`houseRoomsOf`。`house` の無い古いサーバーでは `model_url` のリビング 1 部屋）、描く建物（`shellsOf`・`shellUrlsOf`・`hasHouseModel`）、部屋と家全体の外形（`roomBounds`・`houseBounds`。内寸 + 壁の厚さ）、出入口のある壁の向き（`doorSidesOf`。家全体を見下ろす画面でいつもカットする。今は空）、カメラに家全体を収める見る先と距離（`frameCenter`・`fitDistance`・`cornersOf`）、壁の高さ `WALL_TOP`（4.2 m）。数値の部屋の定義は書かない |
| `scenes/home/HomeObjects.tsx` | 配置 JSON（`layout`）と家具の一覧（`catalog`）のとおりに、家具と作品を置く。家具と作品を描くのは、どの 3D 画面でもここだけ。家具と床の作品は、部屋ごとの `ROOM_<部屋 id>` のグループ（部屋の中心 `house.rooms[].origin` へ平行移動。`house` を props で渡す。無ければ原点）の中に、配置 JSON の位置（部屋の中の位置）のまま置く。家具は `FURN_<id>`、作品は `ARTWORK_<id>` のグループで、家具の上の作品は家具のグループの子にする（部屋の平行移動は家具に 1 回だけ掛かる）。スマホなど（`pointer: coarse`）では、カメラに近い作品 6 つだけを置く（⑫ では `maxArtworks` で全部置く）。作品の大きさは、`slots` の実寸（`artwork.model_size`）を置き場所の枠（面の `art_fit`、床は `FLOOR_ART_FIT`）に収める倍率を `displayScale` で計算して、`FittedModel` に `scale` で渡す（`slots[].scale` と同じ式。下書きで回した・載せ換えた作品も、保存を待たずにその大きさになる。親の家具が見つからない作品は `slots[].scale` を使う。実寸が分からない作品は `scale` を渡さず、`fit` に収める）。⑫ 用に `onObjectPointerDown`（物を押した）と `previewTransform`（ドラッグ中の仮の位置と向き。作品は載せ換え先の `parentId`・`surface`（床なら `roomId`）も持ち、新しい家具のグループの下（床なら部屋のグループ）に描く）を受け取る。GLB の載り外しのほか、置いた物の位置・向き・部屋が変わったときも `onReady` を呼ぶ（⑪ が当たり判定を作り直す）。`memoryBadges` を付けると、おもいでのある作品（`slots[].artwork.memory_counts`）の上に drei の `Html` で丸い印（声があれば音符と色付き、無ければ動画か写真の印と数）を出し、押すと `onSelect`（②' で使う。`.css` は印の見た目） |
| `scenes/home/cutaway.ts` | 壁の上の部分を隠す（`applyCutaway(root, sides)`。`sides` の向きの壁だけを隠し、ほかは元に戻す。`null` で全部戻す）と、カメラの側の 2 面を選ぶ（`facingSides(dx, dz, prev)`。部屋の中心から見たカメラの位置で、dx > 0 なら東、dz > 0 なら南。`prev` を渡すと 0.4 m のゆらぎ止め）。家の GLB の `userData`（`side`・`role`）を見る。GLB の `cutaway` の印（南東から見るときの向き）は使わない |
| `scenes/home/placement.ts` | 置けるかどうか（`canPlace`。3 つ目の引数 `ctx` に、理由の文言の名前 `nameOf`・作品の実寸 `sizeOf`・部屋の定義 `house` を渡す。`house` を渡すと出入口の前にも置かせない。今の家には出入口が無い）・作品の大きさ（`displayScale`・`placedSize`・`artRect`）・`slots` から作品の実寸を引く（`sizesFromSlots`）・部屋（`roomOrigin`・`roomOf`・部屋ごとの範囲 `roomRect(layout, roomId)`・出入口の前 `doorZones`）・世界座標（`worldOf`。部屋の中心を足す）・面の区切り方（`cellGrid`）・面や部屋の縁に寄せる（`clampToRect`・`clampObject`）と、模様替えの操作（`addFurniture`（部屋を指定）・`rotateObject`・`removeObject`・`replaceObject`）。three.js を使わない純粋な関数だけ。`backend/home/geometry.go` と同じ計算で、各ルールの横に対応する Go のテストの名前を書いている。`npm run check:placement` がこのファイルだけを出力して照合するので、実行時の import は書かない（型も `api/types.ts` から読む） |
| `scenes/home/theme.ts` | 壁紙と床材（テーマ）を家の建物に当てる（`applyTheme`）。`MuseumModel` から呼ばれる |
| `scenes/home/ClampTarget.tsx` | 視点の中心（`OrbitControls` の `target`）を、家の外形（`houseBounds`）から 0.5 m 内側・高さ 0.4〜2.5 m の中に収める。②⑤ で使う |
| `scenes/CameraFlight.tsx` | カメラを目的地へなめらかに移動させる |
| `scenes/HomeScene.tsx` | ②'おへや。画面いっぱいに、カメラの側の壁をカットした家（今はリビングだけ）を出す。はじめはリビングの中の近景：見る先 `LOOK_AT`（リビングの中心の少し北）から向き `DIRECTION`（東のやや南の、壁より上から約 37° 見下ろす）に、決まった距離 `START_DISTANCE`（8 m。画面の縦横では変えない）、画角 56°。中央にローテーブル、奥に棚が入る。ドラッグでぐるりと見回せる（`OrbitControls`。上下の角度は ⑤ と同じ 0.15π〜0.5π、平行移動はしない。視点の中心は `ClampTarget`）。距離は 3.5 m（作品に寄れる）から、全部の部屋の外形が画面に収まる距離（`fitDistance`）まで。引けば家全体まで見える。画面の大きさが変わったら収まる距離を測り直して、離れられる距離とカメラの `far`（いちばん離れても家の奥が切れない長さ）だけを変える。カメラを置くのははじめの 1 回だけで、置き直さない。放っておくとゆっくり自動で回る（`IdleRotate`。`autoRotateSpeed` 0.25 を 60 fps 換算で使い、1 周 240 秒。触ると止まり、最後の操作から 6 秒で再開。ページが隠れている間と「視差効果を減らす」の端末では回さない）。作品をタップすると `onSelect` |
| `scenes/MuseumScene.tsx` | ⑤おうちの中。カメラの側の壁をカットした家（今はリビングだけ）を、ドラッグでぐるりと見回す（水平の向きに制限は無い）。はじめはリビングを南東から見渡す位置。`?focus=` ならその作品の正面へ寄る。`?room=` ならその部屋の中心へ寄る。視点の中心は家の外形の中だけを動く（`home/ClampTarget.tsx`）。作品をクリックで詳細へ |
| `scenes/StackScene.tsx` | ②ホームの積み上げの建物。ある年齢のおへや（`/api/ages/{age}` の `rooms`。1 階から）を、1 階分の高さ `FLOOR_PITCH`（壁の高さ 4.2 m + 床の下の土台 0.2 m。上の階が下の階の壁の上にそのまま乗る）ずつ上へずらしたグループに入れて縦に重ね、南東の斜め上（水平から約 26°。天井が高いので、上の階の床の下から下の階の中も見える）から、全部の階が収まる距離（`fitDistance`。余白 `MARGIN` は 1 より小さく、1 部屋なら手前の角が少し画面の外に出るくらいまで寄る）で見下ろす。建物・家具・作品はほかの画面と同じ `HouseShells`（`cutaway`。カメラの側の 2 面をカット）と `HomeObjects` で、階ごとに `museumOf` で 1 おへや分の `Museum` の形にして渡す。3D の上には文字を出さず、階を押すと `onRoom`（押してから離すまでに `TAP_SLOP` より動いたら、見回すドラッグなので入らない）。どの階かのボタンは Home が建物の下に出す（`.home-floors`。2 階以上のとき）。ドラッグで回せる（`OrbitControls`。平行移動なし）。変化があるときだけ描く（`frameloop="demand"`）。`onReady` は全部の階の建物がそろったとき。机の上の模型のように見せる仕上げ（`DioramaEffects`）を付ける。引いて見ると何もない床ばかりにならないよう、部屋を横方向に縮めて描き（建物のグループを `[s, 1, s]`）、家具と作品を中へ寄せた配置（`home/compact.ts`）で置く |
| `scenes/home/compact.ts` | ②の積み上げの建物で、部屋を狭く見せるための配置（表示だけ。保存しない）。部屋を s 倍に縮め、床の物は位置を s 倍して壁から 12 cm の内側へ、壁の家具と壁に掛けた作品は縮めた壁に付け直す。家具の上の作品と物の大きさはそのまま。s は、寄せた配置が `validateLayout` に通るいちばん小さい値（0.6〜0.95。全部の階で同じ。`compactScale`） |
| `scenes/DioramaEffects.tsx` | ②の積み上げの建物の仕上げ。南西の斜め上から差す暖かい光（影を落とす。`Stage` の `shadows` で影を有効にし、まわりの光は弱める）と建物の下の接地の影（drei の `ContactShadows`）、仕上げのパス（隅の陰 GTAO・画面の上下だけをぼかすティルトシフト・周辺減光。`EffectComposer` で描く）。建物や家具が読み込まれたら、全部のメッシュに影を付け直す（`useShadowEverything`）。タッチの端末では隅の陰を省き、影の解像度を下げる |
| `scenes/PreviewScene.tsx` | ④3D プレビュー。リビングの中心（`house` の `hub` の `origin`）の台座の上で作品が回る（家具は置かない。建物は `house.rooms` の全部の部屋（今はリビング）を置き、手前（カメラの側）の壁だけカットする） |
| `scenes/WalkScene.tsx` | ⑪鑑賞モード。家の中を一人称で歩く（今はリビングの中だけ。出入口のある家なら、くぐってほかの部屋へも行ける）。照準の先の作品を選ぶ。家具にも当たる。天井とダウンライトは部屋ごと。PC はキーボードとマウス（`walk/FirstPersonControls.tsx`）、タッチの端末（画面が `touch` で渡す）は仮想スティックとなぞる操作（`walk/TouchControls.tsx`）で、タッチのときは画面の仕上げなどを省いた軽い表示にする。部品は `scenes/walk/` にあり、説明は [walk.md](walk.md) |
| `scenes/HomeEditScene.tsx` | ⑫模様替え。カメラの側の壁をカットした家（今はリビングだけ）を斜め上から見下ろし（はじめは南東から。ドラッグでどの向きにも回せる）、家具や作品を押して選ぶ・ドラッグで動かす。画面で選んだ部屋（`roomId`）へカメラが寄る（`RoomCamera`。はじめは南東から、切り替えたときはそのとき見ている向きのままで、距離は部屋の大きさの比で伸び縮みさせる）。どの部屋の物も選べるが、物は自分の部屋から出ない。作品は、ポインタの先の同じ部屋の家具の面（天板・本棚の段）か床へ載せ換えられる。選んだ物の下に板を敷き、置ける場所なら緑、置けない場所なら赤にする。出入口のある部屋では、ドラッグ中にその部屋の出入口の前を薄い赤で示す（`DoorZones`。今は出入口が無いので出ない）。R で 90° 回す、Delete / Backspace で消す、Esc で選ぶのをやめる。部屋を切り替えるとドラッグをやめる |

- **画面から `three/scenes/` の中を直接 import しないでください。** 必ず `import { ... } from '../three'` を使います。直接読むと three.js が最初の読み込みに混ざり、最初の表示が遅くなります。
- ビルドでは `StackScene`・`WalkScene`・`HomeEditScene`・`TheaterScene` などの画面別チャンクと、モデル読み込みなどの共通チャンクに分かれます。ホームを開くだけでは、鑑賞モード・模様替え・シアターのチャンクは取得しません。GLB の先読みも `models.tsx` だけを読み込みます。
- ホームは建物がそろえば表示し、作品の読み込み通知で表示開始を延期しません。階への入室は部屋の外形の箱で当たり判定し、作品の細かい形まで調べません。描画の DPR は最大 1.5、隅の陰（GTAO）は縦横半分の解像度です。影は作品・家具・テーマ・壁のカットが変わったときだけ更新し、カメラが動くだけの間は再利用します（`HouseShells.onCutawayChange`・`DioramaLight.version`）。作品は全点表示し、配置の保存・置き方の判定は変えません。
- `/api/museum` の `slots` は、配置 JSON から Go が計算した世界座標です（飾っている作品だけ。部屋の中心込み）。カメラを作品に寄せる、近い作品を選ぶ、などに使います。家具は `layout` と `catalog` から `HomeObjects` が置きます。家具の上の作品は、配置 JSON の位置（載せている面の中心から。面は `catalog` の `surfaces`）に置きます。
- `/api/museum` の `house` は家の形（部屋ごとの `origin`・`size`・`doors`・`cutaway`・建物の GLB の `model_url`、壁の厚さ）です。今の `rooms` は hub の 1 件で、`doors` は `[]` です。部屋の位置や大きさが要るときは、必ずここから読みます（`house.ts`・`placement.ts` の `roomOrigin`・`doorZones`）。`house` の無い古いサーバーのときだけ、`model_url` のリビング 1 部屋として扱います（`houseRoomsOf`）。今のサーバーの `model_url` はリビングだけの `home-empty.glb` で、前の版の Web のために返しているだけです。
- 家の中の作品の大きさは、実寸（`slots[].artwork.model_size`。登録時に Go が GLB から測った値）× 倍率です。倍率は、作品の向き（配置 JSON の `rotationY`）で回した縦横と高さが置き場所の枠 `fit` に収まる、いちばん大きい値です（`placement.ts` の `displayScale`。Go の `DisplayScale` と同じ式で、`slots[].scale` と一致する）。枠は、家具の上なら載せている面の `art_fit`（本棚の段では上の棚板にぶつからない高さ）、床なら 0.8 × 1.0 × 0.8 m です。
- `model_kind` が `custom` の作品（登録時に渡した GLB と、サンプルの作品 33 点。実寸のモデル）は 1 倍まで（ふつうは拡大しない。ただし枠に対して小さすぎる物は、枠に収まる最大の大きさの `CUSTOM_MIN_FILL`（0.6）まで大きくする）、それ以外（写真から作った額縁・スタンド）は枠いっぱいの大きさにします。置けるかどうかの判定も、この置いた後の大きさ（`placedSize`・`artRect`）で調べます。
- 実寸が分からない作品（`model_size` が null）は、`FittedModel` が範囲 `fit` に収めます（水平方向は対角線の長さで合わせる。`custom` なら `noUpscale` で縮めるだけ）。判定では枠そのものを作品の大きさとして扱います。④ 3D プレビューも `FittedModel` で、台座の上の範囲に収めます。

### 模様替えの仕組み（⑫）

1. **下書き：** `HomeEdit.tsx` は、`/api/museum` の配置 JSON を下書き（`draft`）として持ち、3D（`HomeEditScene`）にはこの下書きを渡します。保存していない変更がある間は、サーバーの配置で下書きを上書きしません。
2. **部屋：** 選んでいる部屋（`room`。はじめは `hub`）を `HomeEditScene` の `roomId` に渡し、カメラをその部屋へ寄せます。テーマ・家具の追加・作品の追加は、この部屋に入ります。画面の下の部屋の切り替え（`Segmented`）は `house.rooms` にある部屋だけを出し、1 部屋なら出さないので、今は出ません（シートの題も「追加」だけ）。部屋が 2 つ以上あるときは、切り替えると、選んでいる物と置けない理由の表示をやめ、ドラッグの途中なら元に戻します（シートの題は「追加（〇〇）」になる）。
3. **判定：** ドラッグ中は、ポインタが動くたびに置き先を決め、`placement.ts` の `canPlace` で置けるかどうかを調べて、板を緑・赤に変えます（置けない理由は画面下に出ます）。
   - 物は、押したときの部屋（`roomOf`）から出しません。家具と床の作品の位置は部屋の中の位置なので、ポインタの先の世界座標から部屋の中心（`roomOrigin`）を引いてから寄せます。
   - 家具は、押した点の高さの水平な面の上で動き、自分の部屋の中（壁から 12 cm。`roomRect(layout, roomId)`）に寄せます（`clampToRect`）。上の作品は家具のグループの子なので一緒に動きます。
   - 作品は、ポインタの先の家具に面があれば、その面に載せ換えます。レイは同じ部屋の家具のグループ（`FURN_`）にだけ当て、作品（`ARTWORK_`）の当たりは飛ばします。面は、当たった高さ + 5 cm 以下でいちばん高いもの（本棚なら指した段）です。家具に当たらない（面の無い家具に当たったときも。今の家具の一覧には無い）ときは、作品の部屋の床に置きます。どちらも作品の置いた後の大きさで、面の平らな所の縁・部屋の中に寄せます（`clampToRect`）。
   - 1 cm に丸めてから寄せるので、丸めてはみ出すことはありません。押した点と物の中心のずれは、押したときと同じ家具・面（床なら床）の上にいる間だけ保ちます。
   - 出入口のある部屋では、出入口の前（`doorZones`。旧版と同じ大きさ）にかかると赤になり、ドラッグ中は床の物の部屋の出入口の前を薄い赤で示します（今の家には出入口が無いので、どちらも起きません）。`canPlace` の候補はいつも「動かした物」なので、出入口のあった旧版が保存のときに動かした物だけを調べていた（`DoorPolicy::OnlyMoved`）のと合っています。前から出入口の前にある物は、そのまま描き、選ぶこともできます（出入口の前の中で動かす・回すと赤になる）。
   - 縁で止まるので、赤くなるのはほとんどがほかの物と重なるときです（実寸の分からない作品を奥行きの浅い面で 90° 回したときは、はみ出しで赤くなります）。
   - 作品の実寸は `slots` から `sizesFromSlots` で引きます。`HomeEditScene` の `canPlace`、`HomeEdit.tsx` の `rotateObject` には `{ nameOf, sizeOf, house }`、`addFurniture` には部屋の id と `{ sizeOf, house }` を渡します。
   - 「回す」（+90°）は、回した後に面や部屋の中へ寄せ直してから（`clampObject`）調べ、ほかの物と重なるとき（出入口のある部屋では出入口の前にかかるときも）は理由を出して回しません。
4. **確定：** 置ける場所で離すと、新しい配置（ほかの家具・本棚の段・床へ載せ換えた作品は、新しい `parentId`・`surface`、床なら部屋の `roomId`）を `commit` します（元に戻すの履歴に積む。30 回まで）。置けない場所で離すと、物は元の位置に戻り、理由をお知らせ（`useToast`）に出します。
5. **自動保存：** 最後の操作から 600 ms たつと、`useSaveLayout`（`PUT /api/home/layout`）で保存します。画面を離れるときはすぐに保存し、タブを閉じる・再読み込みするとき（`pagehide`）は `saveLayoutOnLeave`（`keepalive` 付きの `fetch`）で送ります。サーバーが 400 を返したときは、その文言をお知らせに出し、下書きをサーバーの配置に戻します（元に戻すの履歴も消えます）。
6. **追加：** 「追加」のシートの「家具」は、`addFurniture` が選んでいる部屋の中心から 0.5 m おきに渦巻き状に空きを探して置きます（向きは 0。出入口のある部屋では出入口の前を避ける）。置く場所が無ければ「〇〇に置く場所がありません」と出ます。「作品」は飾っていない作品の一覧で、選ぶと保存を済ませてから `POST /api/artworks/:id/display` を本文 `{ room_id: 選んでいる部屋 }` で送り（`useDisplay` の `roomId`。`house` の無い古いサーバーには送らない）、置き場所はサーバーがその部屋の中から選びます（空きが無ければ、サーバーがその部屋に家具を 1 つ足してその上に置き、取り直した配置に家具も入る）。家具を足す場所も無ければ 409 の文言（「4さいのおへや は、家具を足す場所も無いほどいっぱいです…」）をお知らせに出します。
7. **テーマ：** 選んでいる部屋の下書きの `rooms[部屋].wall`・`floor` だけを変えます（ほかの部屋はそのまま）。`HouseShells` が下書きの `rooms[部屋]` を部屋ごとの建物に当てるので、保存を待たずにその場で変わります。

- **Go の `backend/home/geometry.go` と `placement.ts` の検証を揃える。** 正は Go です（`CheckPlacement`・`DisplayScale`・`PlacedSize`・`WorldOf` と配置テスト）。片方だけ変えると、Web では緑なのに保存で 400 になる（またはその逆）ことになります。決まりを変えたら、`cd backend && go test ./home -run TestPlacementFixtures -update-placement` で総当たり表（`backend/src/testdata/placement-cases.json`）を作り直し、`go test ./...` と `npm run check:placement` の両方を通します（手順は [AGENTS.md](../AGENTS.md) の「守ること」）。面に載せる作品の枠（`art_fit`）だけは、Go が計算して `catalog` の `surfaces` に入れて返すので、Web では計算しません。
- **テーマ（`theme.ts`）：** 家の GLB のメッシュの `userData.role`（`wall_lower`・`wall_upper`・`floor`）を見て、壁と床の材質だけを `catalog.materials` のテクスチャで作った材質に差し替えます（幅木・柱・土台はそのまま。GLB に焼き込まれた白壁・オークの床を選んだときは GLB の材質に戻す）。テーマは建物（部屋）ごとに当てます。`userData.faceRoom` の印がある壁（共有する壁の、隣の部屋に向いた面）だけは、印の部屋のテーマ（`applyTheme` の `faceRooms`）を当てます（部屋を戻したときのため。今のリビングの GLB にはこの印がありません）。下の壁と上の壁では UV の原点の高さが違うので、テクスチャの縦のオフセットをずらして、レンガの模様が高さ 0.92 m の継ぎ目で切れないようにしています。材質は全部の画面で共有しているので、材質そのものを書き換えてはいけません（⑪ は `walk/stageMaterials.ts` で複製してから変えます）。内装セット（finish-pack）の素材は、壁紙・床材の名前と素材の id が同じで、GLB に焼き込みが無いのでいつもテクスチャを貼ります。色の画像が仕上がりの色なので、材質の色は白です（白壁 `plaster` の色の補正は `plaster` だけ）。幅木・枠は変えません。
- 今の模様替えでは、部屋の大きさの変更・増築と、物を部屋をまたいで動かすことは、まだできません。

## スタイル

### どこに書くか

| 使う場所 | 書く場所 | 例 |
|---|---|---|
| 1 つの画面だけ | `pages/画面名.css` | ホームの下段の並び → `pages/Home.css` |
| 1 つの部品だけ | `components/部品名.css` | 上部のバー → `components/NavBar.css` |
| 2 か所以上 | `styles/` | ボタン → `styles/buttons.css` |

各 `.tsx` は、自分の `.css` を最後の import で読み込みます（`import './Home.css'`）。
読み込みの順番は「`styles/`（`main.tsx` で最初に読む）→ 部品の `.css` → 画面の `.css`」です。CSS は後から読んだ方が優先されるので、画面の `.css` で部品や共通の指定を上書きできます。逆に、部品の `.css` どうしで同じ要素の同じ項目を指定し合わないでください（どちらが勝つかが import の順番で変わってしまいます）。

### `styles/`（2 か所以上で使うもの）

`styles/index.css` が、次の順に読み込みます。

| ファイル | 内容 |
|---|---|
| `tokens.css` | 色・フォント・動きの速さなどの CSS 変数 |
| `base.css` | 全体の基本設定（リセット、フォーカス、`.serif`、`.num`、`.visually-hidden`、「視差効果を減らす」設定） |
| `glass.css` | ガラス素材（`.glass`、`.glass-dark`） |
| `buttons.css` | ボタン（`.btn` と種類）、紙の上のアイコンボタン（`.icon-btn`）、押したときの反応（`.pressable`） |
| `layout.css` | 画面の余白（`.page`）、セクションの見出し（`.section-head`）、3 列の並び（`.grid-3`）、シートやメニューの後ろの幕（`.scrim`） |
| `common.css` | 作品の画像の枠（`.thumb`）、飾っている印（`.on-view`）、読み込み中（`.skeleton`）、アバター（`.avatar`）、補足の文字（`.eyebrow`、`.hint`、`.empty`、`.note`、`.count-caption`） |
| `form.css` | 入力欄（`.form`、`.field`、`.input`、`.textarea` など） |
| `list.css` | 設定アプリ風のリスト（`.list-group`、`.list-item`） |
| `stage-overlay.css` | 3D や画像の上に重ねる上部の操作列（詳細・3D プレビュー・おうちの中で共通） |
| `caption.css` | 作品のキャプション（詳細・3D プレビューで共通） |
| `gallery.css` | 作品の並び（`.collection-grid`。既定 2 列、`.compact` で 3 列）と、空のとき・読み込めなかったときの表示（`.collection-empty`）。⑧ 作品一覧と ⑧' アルバムで共通 |
| `drag-scroll.css` | 横に流れる列（`data-drag-scroll`）の、マウスのときの手の形と、動かしているあいだの文字選びの止め方。動きは `dragScroll.ts` |

このほか、アプリの外枠（`.app`）は `App.css`、画面遷移のアニメーションは `nav.css` にあります。

### デザインの決まり

- **色は CSS 変数を使う。** `styles/tokens.css` の `--paper`（紙の色）、`--ink`（文字の色）、`--accent`（差し色）などを使います。色を変えたいときは `tokens.css` だけを変えます。
- **フォントは 2 種類。** 本文は `--sans`（Zen Kaku Gothic New）、タイトルや作品名は `--serif`（Shippori Mincho）。
- **ガラスは、3D や画像の上に浮かぶ部品だけに使う。** 下部タブ、3D の上のボタン（`GlassButton`）、「⋯」のメニューなどです。紙の背景の上では `.icon-btn` を使います。何にでもガラスを付けると、見た目のバランスが崩れます。
- **ボタンは `.btn` に種類を足す。** 主な操作は `.btn-filled`（黒）、次の操作は `.btn-outline`（線）、ほかに `.btn-gray`、`.btn-plain`（文字だけ）、`.btn-destructive`（削除）、小さくするときは `.btn-small`。
- **角の曲線（`corner-shape: squircle`）は、その部品の `.css` の最後に `@supports` で書く。** 対応しているブラウザでだけ、角が iOS のような曲線になります。
- **クラス名と `@keyframes` の名前はアプリ全体で共通です。** ファイルを分けても名前の衝突は防げません。新しく足すときは、同じ名前がないかを検索してから付けてください。`@keyframes` は、同じ名前があると後から読んだ方だけが使われます。
- 余白の微調整など 1 か所だけのものは、画面のコードに `style={{ ... }}` で書いています。2 か所以上で使うなら CSS に移してください。

## データの取り方（`api/`）

Go のファイルと対応するように分けています。

| ファイル | 内容 | Go 側 |
|---|---|---|
| `index.ts` | 入口。画面からは `import { useMuseum } from '../api'` で読み込む | |
| `types.ts` | API の型。Go の構造体名をコメントに書いている。配置 JSON（`Layout`。v5。`rooms` は `hub` だけ）だけは camelCase。テーマの型（`HomeTheme`・`HomeMaterial`・`WallFinish`・`FloorFinish`）、部屋の型（`RoomId`・`Side`・`LayoutRoom`）と家の形（`House`・`HouseRoom`・`HouseDoor`。`Museum.house`）もここ | DTO（`ArtworkDto`、`MuseumOverview`、`Layout`、`HouseView` など） |
| `client.ts` | 通信の共通処理（`request`、`ApiError`）、TanStack Query の設定、キャッシュのキー | `backend/api/server.go`（`{ "error": "..." }` の形） |
| `museum.ts` | おへや 1 つの全体像（家の GLB・配置 JSON・家具の一覧・飾っている作品）と設定：`useMuseum({ roomId })`（キャッシュのキーは `keys.museumOf(roomId)`）、`useSettings`、`useUpdateSettings`（お誕生日を変えると作品のおへやが変わるので、年齢の一覧・おへや・作品も取り直す） | `backend/api/museumviews.go` |
| `ages.ts` | 年齢とおへや：`useAges`（`GET /api/ages`）、`useAgeStack(age)`（`GET /api/ages/{age}`）、`useAddRoom`（`POST /api/ages/{age}/rooms`）、`useDeleteRoom`（`DELETE /api/rooms/{id}`。② の「…」→「おへやを削除」） | `backend/api/rooms.go` |
| `home.ts` | おへや 1 つの配置 JSON の読み書き（どれも `roomId` を取り、`?room=` を付ける）：`useLayout`（`GET /api/home/layout`）、`useSaveLayout`（`PUT`。保存すると、おうちの全体像と作品の一覧も取り直す。置き方がおかしいと 400 で、Go の日本語の文言の `ApiError` になる）、`saveLayoutOnLeave`（画面を閉じるときに `keepalive` で送る。結果は待たない）。⑫ は配置を `useMuseum` から読み、`useLayout` は今は使っていない | `backend/api/rooms.go` |
| `memories.ts` | 作品のおもいで：`useUploadMemory`（`XMLHttpRequest` で送り、進み具合を返す）・`useUpdateMemory`・`useDeleteMemory`（どれも作品の詳細・一覧・おへやを取り直す）、種類の判定 `kindOfFile`（Content-Type、無ければ拡張子）、動画と声の長さ・大きさを測る `probeMedia`、上限 `MEMORY_LIMITS`（Go と同じ） | `backend/api/memories.go` |
| `albums.ts` | アルバム：`useAlbums(artworkId?)`（`GET /api/albums`。作品の id を渡すと、入っているか `contains` 付き）、`useAlbum`、`useCreateAlbum`、`useRenameAlbum`、`useDeleteAlbum`、`useAlbumArtworks`（`PUT /api/albums/{id}/artworks`）。お気に入りの id は `FAVORITES_ALBUM`。アルバムの作品の並びは `useArtworks({ album })` で取る。変えるとアルバムと作品の一覧を取り直す（お気に入りなら作品の詳細も） | `backend/api/albums.go` |
| `artworks.ts` | 作品：取得は `useArtworks`、`useArtwork`、画面の外から詳細を取る `fetchArtworkDetail`（⑪ の声）。変更は `useCreateArtwork`（登録。サーバーが作った年齢のおへやに飾るので、返る作品の `displayed`・`room_name` を見て ③ が「〇〇に飾りました」を出す）、`useUpdateArtwork`、`useDeleteArtwork`、`useFavorite`、`useDisplay`（おうちに飾る・飾るのをやめる。`roomId`（おへやの id）を渡すと本文 `{ room_id }` でそのおへやに飾る。省くと、作品の年齢のおへやにサーバーが置く） | `backend/api/artworks.go` |

- 型は Go の API の形と同じです。API の項目を増やしたら、`types.ts` の型も合わせます。
- 変更が成功すると、関係する一覧・おうちの情報・配置 JSON を自動で取り直します（`useInvalidate`）。画面側で取り直す処理を書く必要はありません。
- 一覧で取得済みの作品は、詳細画面を開いた瞬間に表示されます（`placeholderData`）。
- 起動時の `/` は `/collection` へ置き換えて作品一覧を表示します。ホームは `/home` です。`index.html` では最初に使う `/api/artworks?sort=made` を先読みします。

## 画面遷移（`nav.ts` と `nav.css`）

iOS 風のアニメーションは、ブラウザの View Transitions API で作っています。

- 画面の移動には `useNav()` を使います。

  | 関数 | 動き |
  |---|---|
  | `nav.push(to, 作品ID?)` | 右から次の画面が重なる。作品 ID を渡すと、その作品の画像が次の画面へつながって動く |
  | `nav.back(fallback)` | push の逆 |
  | `nav.modal(to)` | 下からせり上がる |
  | `nav.dismiss(fallback)` | modal の逆 |
  | `nav.zoom(to, 押した所)` | 押した所（`clientX`・`clientY`）を中心に、次の画面が小さい所から拡大しながら開き、前の画面は少し拡大して奥へ下がる。3D の中の物を押して別の画面へ行くとき（⑦' シアターの作品 → ⑥）に使う。押した所は履歴の `state`（`navZoom`）に残り、開いた画面から `nav.back` で戻ると、自動で逆（`unzoom`：押した所へ縮みながら消える）になる |
  | `nav.tab(to)` | 素早いクロスフェード |
  | `nav.replace(to)` | 履歴を置き換えて進む（登録 → プレビューなど） |

- リンクには `TLink`（`kind` で種類を選ぶ）を使います。普通の `<a>` や React Router の `Link` だと、アニメーションが付きません。
- `App.tsx` の `BrowserRouter` は `useTransitions={false}` にしています。React Router の内部の `startTransition` によって、3D の Suspense と画面の移動が待ち合わせになるのを避けるためです。画面遷移のアニメーションは引き続き `nav.ts` の View Transitions API で行います。
- 仕組み：
  1. `nav.ts` が `<html>` に `data-nav="push"` などの印を付けて、`document.startViewTransition` を始める。
  2. その中で画面を切り替え、`App.tsx` に置いた `RouteRendered` が「新しい画面の描画が終わった」と知らせる。
  3. `nav.css` が、印の種類に合わせて古い画面と新しい画面を動かす。
- 長さ（`nav.css`）：push / pop 0.32 秒、modal / dismiss 0.3 秒、zoom 0.42 秒 / unzoom 0.34 秒（拡大縮小と薄さだけ。`clip-path` は毎フレーム描き直しになり重いので使わない。中心は `nav.ts` が `<html>` の `--nav-x`・`--nav-y` に入れる。バーとタブも画面と一緒に動く）、tab / fade 0.18 秒、上部のバーと下部タブ 0.2 秒。どれも、はね返らない ease-out（`tokens.css` の `--ease-out`）です。長くすると、前の画面が残っているように見えます。古い画面の写しには `filter`（明るさ）をかけず、少し薄くするだけにしています（画面全体の写しに `filter` をかけると、毎フレーム描き直しになって重い）。アプリの外（PC での背景）は動かしません（`root` は `animation: none`）。
- 3D の画面は、遷移のアニメーションが終わってからキャンバスを置きます。`nav.ts` が動いている遷移を覚えていて（`finished` まで。1.2 秒たったら `finished` を待たずに終わったとみなす）、`useNavSettled()` が遷移中は `false` を返します。3D の枠 `three/StageShell.tsx` はこれが `true` になるまで `children`（3D）を置かず、その間は「準備しています…」を出します。WebGL の準備・GLB の複製・シェーダーの準備がアニメーションと重なると、コマ落ちしてアニメーションが長引くためです（⑫ で 0.5 秒の設定が 1.4 秒かかっていた）。遷移なしで開いた画面（URL を直接開いた・ブラウザの戻る）ではすぐに置き、一度置いた 3D は次の遷移が始まっても外しません。
- 遷移が動いている間に次の遷移が始まったら、前の遷移を `skipTransition()` で終わらせてから始めます（前の遷移が新しい画面の描画を待っていれば、それも終わらせる）。前の遷移の後始末で、新しい遷移の `data-nav` や共有要素の名前を消さないようにしています。
- 作品の画像がつながって動く仕組み：`data-share="作品ID"` を付けた要素のうち、`nav.push` に渡した作品 ID と一致するものだけに名前（`view-transition-name`）を付けます。
- アプリ全体（`.app`）、上部のバー（`.navbar`）、下部タブ（`.tabbar-wrap`）は別々に動きます。push ではバーとタブはその場で切り替わり、モーダルでは画面と一緒に動きます。
- 対応していないブラウザ（Firefox や古い Safari）と、「視差効果を減らす」設定の端末では、アニメーションなしで切り替わります。ブラウザの戻るボタンでもアニメーションは付きません。

## よくある変更

- **画面を足す：** `pages/` に `画面名.tsx` を作り、`App.tsx` に `Route` を足します。専用の見た目があれば `pages/画面名.css` を作り、`.tsx` の最後で `import './画面名.css'` します。タブにするなら `components/TabBar.tsx` の `TABS` にも足します。最後に、この文書の画面一覧も更新してください。
- **横に流れる列を足す：** 列の要素に `data-drag-scroll` を付けると、PC のマウスでつかんで動かせます（`dragScroll.ts`。`main.tsx` で 1 回だけ用意する）。指とトラックパッドはブラウザがもともと動かすので、マウスの左ボタンだけを扱います。6 px より動かすとつかんだことになり、離すと動かした速さのぶん流れて止まり、列に `scroll-snap` があれば項目にそろえて止まります。動かしたあとのクリック（離したところのボタン）は捨てます。入力欄・スライダー・音声や動画の再生バーの上と、`data-no-drag-scroll` の中では始めません。今付けている列：月のダイヤル・年・アルバムの棚（⑧）、memoria の「同じころの作品」「音声が残ってる作品」「作品にまつわる動画」（⑦）、シアターの期間のチップ（⑦'）、ホームの年齢・階（②）、作品の詳細のおもいで（⑥）
- **部品を足す：** `components/` に `部品名.tsx`（と `部品名.css`）を作り、`components/index.ts` に `export` を足します。
- **色やフォントを変える：** `styles/tokens.css` を変えます。
- **API の項目を使う：** Go の DTO に項目を足す → `api/types.ts` の型に足す → 画面で使う、の順です。
- **3D の見え方を変える：** 照明と背景色は `three/scenes/Stage.tsx`、カメラの位置は各 `three/scenes/〇〇Scene.tsx` です。

## 確認

- 型チェックとビルド：`cd web && npm run build`
- 置けるかどうかの判定が Go と同じか：`cd web && npm run check:placement`。`tsc -p tsconfig.check.json` で `placement.ts` だけを `node_modules/.cache/placement-check/` に出力し、`scripts/check-placement.mjs` が Go の総当たり表（`backend/src/testdata/placement-cases.json`）を計算し直して、寄せた位置・倍率・置けるかどうかを比べます。違いがあれば最初の 20 件を出して、終了コード 1 で終わります。TypeScript を直接読む機能は使わないので、Node 20.19 でも動きます。環境変数 `PLACEMENT_CASES` で別の表を渡せます
  - 今の表はリビングだけ（配置は v5。出入口なし）の表です。`cases` は 4,900 件（面 16 × 作品 35 × 2 つの向き × 寄せる先 4 = 4,480 件と、hub の床 × 作品 35 × 2 × 寄せる先 6 = 420 件。床の行には `room` がある）、`extra` は重なり・壁・床の枠・寸法の分からない作品・45°・床の台座（(3.2, 3.2)）との重なり・以前の出入口の前に置けることの 9 件と、壁の家具の 11 件と、壁に掛ける額縁の 10 件です（`arts[].frame` が写真の額縁。`wall_art_fit` を `placement.ts` の `WALL_ART_FIT` と比べます）。表の `wall`（壁の高さ・掛けられるいちばん低い高さ）を `placement.ts` の `WALL_HEIGHT`・`WALL_MOUNT_MIN` と比べます。部屋の定義は表の `house`（`/api/museum` の `house` と同じ形。hub だけで `doors: []`）、出入口の前の大きさは `door_zone` から読み、`placement.ts` の `DOOR_ZONE_WIDTH`・`DOOR_ZONE_DEPTH` と比べます。
  - 候補（id `cand`）は「新しく置いた物」として、出入口の前も調べます（`canPlace` に `house` を渡す。今は出入口が無いので何も止まらない）。`extra[].moved` が `false` の行は、動かしていない保存済みの物の扱いで、出入口の前を調べません（今の表には無い）。
  - 終わりに `表の形: 部屋ごと（床のケースに room あり）・床のケースの部屋: hub・部屋の定義: 表の house` と `cases 4900 件・extra 30 件・world 0 件 → 違い 0 件` が出れば OK です。リビングだけの v2 の表も読めます（そのときは出入口を調べない）
- 開発中の表示：サーバー（`cd backend && go run ./cmd/memoria`）を起動したうえで、`cd web && npm run dev` → http://localhost:5173
