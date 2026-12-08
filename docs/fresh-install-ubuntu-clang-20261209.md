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

## 未確認・観測事項

- 受信を10秒だけ待つ試行では、8回中3回で映像を確認できなかった（`CAMERA_SESSION_EXPIRED` が1回、映像の統計が出ないものが1回、約265KB受信したがデコード0が1回）。3回のうち2回は、ブラウザー起動直後の最初の要求だった。待ち時間を20秒に延ばした6回はすべて成功した。20秒間のデコード数は7〜96とばらつきがある。検証経路（USB Wi-Fi、ヘッドレスChrome）の影響は切り分けていない。
- 導入後の本体再起動を挟んだ確認は未実施。
