# Ubuntuホストからの新規導入の修正（2026-12-09）

## 経緯

NP1CCが未導入のNP1（ファームウェア202404231204、`np1-owner-recovery.service` は停止中）へ、Ubuntu 26.04のPCから最新main（0.8.3、`401be14`）を [導入手順](installation.md) どおりに導入した。ソースからフルビルドし、標準方式（`deploy.py --serial SERIAL`）で配備した。

## 症状

1. 初回導入が `verify.sh --fresh` の `H.264 recorder hook was not loaded` で失敗した。状態は `hookLoaded:false`、`restartRequired:true`。本体のログは `recorder runtime injection failed: exit status 78` と `recorder-hook readback failed: executable mapping unavailable` だけで、注入に失敗した理由は残っていなかった。
2. 失敗後の自動取り消し（`Install failed; restoring NCC only`）が途中で止まり、NP1CCのサービス・postboot・`enabled` が残ったままになった。続けて実行した `--action uninstall` も、`OTA_POLICY_UNMANAGED` で毎回失敗した。

## 原因

1. 注入器を手動で実行すると、`error=remote dlopen returned null: ...libncc-driverec-hook.so: undefined symbol: __aarch64_cas4_acq_rel` を出した。UbuntuのClang 21は、`--target=aarch64-linux-gnu` に対してAArch64のoutline atomicsを既定で有効にする。そのため、フックにlibgccのヘルパー関数 `__aarch64_cas4_acq_rel` への参照が残る。DriveRecはlibgccを読み込んでいないため、`dlopen` が失敗する。リンクは `-Wl,--allow-shlib-undefined` で成功するため、ビルド時には検出できなかった。WindowsのLLVM（22.1.6）は、AArch64用のGCCが見つからない環境では既定で無効にするため、これまでの検証では再現しなかった。他のネイティブヘルパーは静的リンクのため、同じ問題はない。
2. 新規導入の取り消し（`rollback.sh`）は、先に `ota-policy.sh rollback` でOTA設定を元に戻す。このとき管理記録（`private/ota-policy/ledger.json`）は `Managed:false` として残る。その後に呼ぶ `uninstall.sh` は、記録ファイルがあると `ota-policy.sh uninstall` を実行するが、ncc側は管理外の記録の解除を `OTA_POLICY_UNMANAGED` で拒否する。`set -eu` のため、uninstall.shはここで止まる。記録は残り続けるので、以後のアンインストールも必ず同じ箇所で止まる。

## 対策

- `tools/build-recorder-hook.py` に `-mno-outline-atomics` を指定した。さらに、フックの未解決シンボル（weakを除く）がすべて端末の `libc.so.6`・`libdl.so.2`・`libpthread.so.0` で定義されていることをビルド時に検査し、不足があれば停止する。
- OTAポリシーの `rollback`・`uninstall` は、解除済み（`Managed:false`）の記録に対しては変更せずに成功を返す。所有者の操作（`enable` など）と記録がない場合は、従来どおり `OTA_POLICY_UNMANAGED` で拒否する。
- `uninstall.sh` と所有者復旧方式の取り消しは、管理中（`"Managed":true`）の記録があるときだけOTAの解除を呼ぶ。端末に旧版のnccが入ったまま止まっている場合も、修正後の配備物の `--action uninstall` で取り消せる。
- 注入器が失敗したときは、出力した `error=...` をエラー文に含めてログへ残す。
- [導入手順](installation.md) に、版の確認方法、Linuxでの `python3`・転送ポート、リンク用ファイルの本体での場所、H.264ライブの確認経路を追記した。

## 検証

- `go test`・`go vet`（`otapolicy`・`adapters`）、および録画フック・OTA導入の契約テストが成功した。
- Ubuntu 26.04（Clang 21.1.8、Go 1.27.5、Node.js 24.23.0）でフルビルドが成功した。フラグを外したビルドは、新しい検査が `__aarch64_cas4_acq_rel` で停止することを確認した。
- 実機で失敗後の状態を再現した。`ota-policy.sh rollback` で記録を解除済みにすると、旧版のnccは `uninstall` を `OTA_POLICY_UNMANAGED`（終了コード1）で拒否し、修正版は変更せずに成功した（終了コード0）。旧版のnccが入ったままの端末で、修正後の配備物の `--action uninstall` が `NCC_EXIT_STATUS=0` で完了した。
- 配備ディレクトリを退避し、本体を再起動してフックが読み込まれていない状態から新規導入した。`NCC_EXIT_STATUS=0`、`hookLoaded:true`・`applied:true`・`restartRequired:false` を確認した。
- 録画一覧に導入中に確定した前方・車内の最新MP4（各180秒）が載り、前方・車内のJPEGを取得できた。更新確認は「利用できる新しいバージョンはありません」（0.8.3）を返した。
- 本体APを一時的に有効にし、別のPCからヘッドレスのChromeでWebRTCを受信した。前方・車内とも1920×1080のH.264を受信・デコードし、最初のフレームは0.5〜2秒で表示された。確認後にAPを無効へ戻した。
- 純正のWi-Fi STA接続とNP1CCの全サービスは稼働中で、再起動は0回だった。

## 導入時に気づいた点

- Ubuntu標準のNode.js（22）は要件（24）を満たさず、Goは標準では入っていない。Clang/LLDは追加導入が必要だった。
- `python` コマンドがなく、`python3` が必要だった。
- ADB転送は80/443を使うが、Linuxの一般ユーザーでは失敗する。`--http-port 8080 --port 8443` を指定して回避した。
- リンク用ファイルの本体での場所が文書になかった（`/usr/local/lib/libAplLib.so` と `/usr/local/bin/DriveRec`）。
- 本体の `/etc/version` は `202409101042` を示すが、導入スクリプトが確認するのは `/etc/os-release` の `VERSION_ID`（202404231204）で、こちらは一致していた。
- H.264ライブはWebRTCのUDPを使うため、ADB転送だけでは確認できない。
- 配備後も本体の `/tmp/ncc-stage`（約340MB）が残る。本体の `/tmp` はRAM上のtmpfsのため、削除すると利用可能メモリが約726MBから約1062MBに戻った。`deploy.py` は次回の配備で再転送するので、削除しても問題はない。配備後に自動で削除するかどうかは未対応。

## 導入前の状態からの再検証

修正版が「NP1CC未導入の端末へ、つまずかずに導入できる」ことを確かめるため、端末をNP1CC導入前の状態へ戻してから新規導入を繰り返した。

### 導入前の状態の確認

本体の `/etc`・`/data` は読み取り専用の純正領域に `/overlay` の差分を重ねる構成で、所有者がNP1CC導入前（2026-12-08 14:06）に取った `/overlay/np1-owner-backup/preflight-*` がある。アンインストール・配備ディレクトリの削除・再起動の後、これと比べて次を確認した。

- `/overlay/etc` の差分は、所有者が後から追加したLTEバンド設定と、nccアカウントの作成・削除で残った `passwd-` などの退避ファイル（内容は純正と同じ本体ファイルの旧版）だけ。
- firewall（iptables / ip6tables）、systemdのunit一覧、純正OTAのファイルと属性が導入前と一致。DriveRecにフックが読み込まれていない。
- 録画設定は配備ディレクトリ内にあり、削除で「未保存」に戻る。新規導入は未保存の端末と同じ経路を通る。
- 修正後は `init.post_boot.sh` が導入前と1バイトも違わない内容に戻る。

### 見つかった不具合と修正

1. **標準方式では、再起動後にNP1CCの更新サービスが起動しない。** この機種の `/etc` のoverlayはsystemdの起動処理より後に現れるため、`WantedBy` のリンクでは起動しない。NP1CCの他のサービスは `init.post_boot.sh` のブロックで起動するが、更新サービスのブロックがなかった。再起動後は更新APIが503を返し、中断した更新を戻す `update-recover` も動かない。更新用ブロックを追加し、Web・brokerのブロックより前に置いた。既存の導入は通常の再配備で補い、その場で起動する。
2. **ライブ表示のセッションが残り、4件で新しい閲覧を断る。** 「表示を停止」のDELETE 2件は同じ接続で順に送られ、1件目がbrokerのWebRTC終了処理を約3秒待つ。その間にブラウザーを閉じると、DELETEが届かずにセッションが残る。配信開始済みのセッションは掃除されないため、別々のブラウザーで4件たまると、Webを再起動するまで「配信数の上限です」になった。brokerは終了処理を後で行い、Webは期限＋猶予を過ぎたセッションを掃除し、上限に達したときはbrokerにピアの有無を問い合わせて、切れた閲覧の分を解放する。
3. **NP1CCの再起動後、開いたままのH.264ライブが復帰しない。** 消えたセッションへWebRTC要求を0.5秒ごとに送り、403を受け続けていた。403ではセッションを作り直す。broker・Webを再起動して、2画面とも操作なしで再接続することを確認した。
4. **`init.post_boot.sh` の空行が再配備のたびに増え、アンインストールでも残る。** ブロック削除時に、追加時に入れた空行と改行を取り除くようにした。書き換え失敗時に一時ファイル `init.post_boot.sh.ncc-new` を残さないようにした。

### 最終の確認（`d037106`）

- Ubuntu（Clang 21）とWindows（LLVM 22）でフルビルドが成功した（ビルド内のGoのテストと静的検査を含む）。Windowsでは、Pythonの契約テスト201件と、カメラ関連の画面テストも成功した。
- 導入前の状態から標準方式で新規導入し、`NCC_EXIT_STATUS=0`、`verify`、録画フック（`hookLoaded`・`applied`）、最新MP4、前方・車内のJPEG、更新確認（0.8.4、新しい版なし）を確認した。所要時間は約2分40秒。
- 本体の再起動後も、NP1CCの全unitが再起動前と同じ状態で起動し、更新サービス・フック・更新確認・ライブが動作した。
- 前方・車内のH.264ライブは、管理画面から2画面同時表示を繰り返し、毎回映像が出てセッションが残らないことを確認した（ライブに関わるコードは `d47257e` 以降変更なし）。

### 検証環境による観測

- 本体APと検証用USB Wi-Fiの間で流せるのは、UDPで約5Mbpsだった（2.4GHz、本体のSTAと同じチャネルで動作）。前方10Mbps・車内4Mbpsの映像は送り切れず、NP1CCは古いフレームを捨てて最新の映像を出し続けるため、表示は前方2〜8fps、車内3〜17fps程度になった。録画フックの出力そのものは前方27fps・車内16fpsで、欠落はなかった。
- 検証の途中で、本体の純正STAが起動時に別の登録済みネットワーク（2.4GHzの1ch）を選び、APも1chへ移った。その後はAP経由の往復が0.5〜2秒になり、ページの読み込みも困難になった。ADB転送経由ではWebとライブの準備は正常だった。
- 再起動の時点で書き込み中だった録画は、純正の動作として目次のない読めないファイルになる。
- 計測用の独自スクリプトで見えた `CAMERA_SESSION_EXPIRED` は、ページ自身の起動処理と同時に認証セッションを作ったことによる計測側の問題で、管理画面では起きない。

### 作業上の失敗

再導入の検証で退避した配備ディレクトリ（各約340MB）を5つ残し、`/overlay` を満杯にした。導入は `No space left on device` で止まり、自動の取り消しも途中で止まった。空きを作ってから `--action uninstall` を実行すると、`init.post_boot.sh`・nccアカウント・firewall・純正OTAの状態まで導入前に戻った。[復旧手順](recovery.md) に、退避ディレクトリの削除と満杯時の対処を追記した。

## まっさらな状態からの再導入（2026-12-10、`1804e9f`）

PRの最終版で、純正サービスが稼働しNP1CCがなくroot ADBだけがある状態から、もう一度導入した。

### まっさらな状態にする

1. `deploy.py --action uninstall` を実行した（`NCC_EXIT_STATUS=0`）。
2. 配備ディレクトリ `/overlay/owner-apps/np1-control` と本体の `/tmp/ncc-stage` を削除した。
3. `/overlay/etc` に残っていた `passwd`・`group`・`shadow`・`gshadow` とそれぞれの `-` 付きファイルを削除し、再起動した。これらは導入前のバックアップになく、nccアカウントの作成・削除で上位層に残ったもので、本体の4ファイルは純正と内容・権限が同じだった。

再起動後、導入前のバックアップ（`preflight-20261208T140613Z`）と次の点が一致した。

- `/overlay/etc` のファイル一覧と内容。差分は、所有者がバックアップ取得直後に追加したLTEバンド設定（`initscripts/syschmod.sh` と `np1-band-policy-safe.service`）だけ。
- `init.post_boot.sh`、iptables・ip6tables、systemdのunit一覧（バンド設定の1件を除く）、純正OTAのファイルと属性。
- nccアカウント、NP1CCのunit、DriveRecへのフックの読み込みが、いずれもない。純正の録画とWi-Fi STAは稼働中。

### 導入と確認

- 手順書どおりに、`adb devices -l`、`uid=0(root)`、`np1-owner-recovery.service` が `inactive`（標準導入）、`VERSION_ID` を確認した。
- 成果物を削除してからUbuntuでフルビルドし（終了コード0、作業ツリーの変更なし）、`deploy.py --serial SERIAL` で導入した。163秒で `NCC_EXIT_STATUS=0` になった。エラー・警告に当たる出力は、手順書に記載済みの `Failed to stop np1-control-tailscale.service` だけだった。
- `verify` が成功した。録画フック（`hookLoaded`・`applied`）、最新MP4、前方・車内のJPEG、更新確認（0.8.4、新しい版なし）を確認した。更新用のpost-bootブロックはWebのブロックより前に入った。
- 本体APを一時的に有効にし、管理画面で前方・車内を並べて表示した。3回とも、1920×1080のH.264の最初のフレームが1.3〜3.2秒で表示された。受信は前方18〜20fps、車内16fps。表示後の空き枠は4件中4件だった。
- 再起動後、NP1CCの全unitが再起動前と同じ状態で起動した。`update-recover`・更新サービスはbrokerより前に起動した。`verify`、録画フック、JPEG、更新確認、2画面のライブ（2回）も成功し、空き枠は4件中4件だった。
- 確認後、APを無効に戻し、検証用のWi-Fi接続と本体の `/tmp/ncc-stage` を削除した。

### 観測

- 再起動のとき書き込み中だった録画は、純正の状態でもNP1CC導入後でも、目次（`moov`）のない読めないファイルになった。NP1CC導入後の再起動では、終了処理の途中で録画ファイルがもう一度切り替わり、そのファイルも目次がなかった。前回の起動のログは残らないため、原因は特定していない。NP1CCには、停止時に録画設定を戻す処理はない。

## 未確認

- 実機は1台（ファームウェア202404231204）だけで確認した。
- 所有者復旧方式、Windowsホストからの配備、導入用リリースZIPからの導入は今回の対象外。Windowsではビルドまで確認した。
- 解析PCの内蔵Wi-Fiは変更できないため、家庭内LAN経由のライブは確認していない。
