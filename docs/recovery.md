# 更新・復旧・アンインストール

以下のコマンドはリポジトリのルートから実行します。`SERIAL`は対象NP1のADB識別子です。操作は `tools/device/` のスクリプトで再現できます。

## 状態の確認

```powershell
python tools/deploy.py --serial SERIAL --action verify
```

Webが開かない場合は、ADB接続と管理IP、専用サービスの状態を先に確認してください。自己署名証明書が原因の場合は `http://本体の管理IP/` からも接続できます。

```powershell
adb -s SERIAL shell systemctl status np1-control.service np1-control-broker.service
python tools/connect.py --serial SERIAL
```

## 更新

更新サービスを導入済みの場合は、管理画面から署名済みの互換版を取得できます。初回導入、更新モード、配布手順は [NP1CCの自動更新](np1cc-auto-update.md) を参照してください。

0.8.3以前を標準方式で導入した端末では、本体を再起動すると更新サービスが起動せず、更新画面の確認が失敗します。0.8.4以降の配備物で `python tools/deploy.py --serial SERIAL` を一度実行すると、起動処理に更新サービスを登録し、その場で起動します。

通常の更新は、最新版のソースをビルドして再配備します。

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File tools/build.ps1
python tools/deploy.py --serial SERIAL
```

既に導入済みで、変更対象がWeb / brokerだけの場合は次の更新も利用できます。AP・モデム・純正サービスを更新する代わりには使えません。

```powershell
python tools/deploy.py --serial SERIAL --action web-worker-update
```

Web更新中は開いている画面やライブ配信が一時切断します。設定が変わらないのに接続を繰り返し失う場合は、ブラウザーだけでなく専用サービスのログと本体の起動状態を確認してください。

所有者用復旧サービス経由の導入には `web-worker-update` を使用できます。初回導入全体を取り消す場合は `python tools/deploy.py --serial SERIAL --action rollback-owner-recovery` を実行します。専用unitsと起動時の依存登録を取り除き、設定・状態と検証記録を `/overlay/owner-apps/np1-control.removed-<UTC時刻>` に保存します。

### NP1CC 0.5.1 の回線修正

標準導入済みの本体では、通常ビルド後に `python tools/deploy-uplink-update.py --serial SERIAL --version 0.5.1` でWebと回線切替の専用部品だけを更新できます。TCP経由の場合は、以前USBで `tools/connect.py` が取得した証明書指紋の記録を `--tailnet-certificate-file` で指定します。処理は本体側で続くため、回線が一時切断されても再実行せず、表示された処理の終了を待ってください。

検証で失敗すると、保存した旧バイナリ・旧ユニット・旧ヘルパーに自動で戻します。正常終了後に明示的に戻す場合は、同じビルドを使い、同じコマンドに `--rollback BACKUP_NAME`（配備時に表示されたバックアップのディレクトリ名）を追加します。別バージョンが適用済みなら上書きしません。

## ロールバック

```powershell
python tools/deploy.py --serial SERIAL --action rollback
```

導入時の復旧コピーは本体の `/overlay/owner-apps/np1-control/recovery/` に保存します。ロールバックは直前の本プロジェクトのバイナリ・unit・設定を対象にします。初回導入の取り消しはアンインストール相当です。純正ファームウェア全体を復元する機能ではありません。

## アンインストール

```powershell
python tools/deploy.py --serial SERIAL --action uninstall
```

OTAの見張り役を止め、更新処理の通信遮断チェーンと停止フラグの変更不可属性を外してから、専用unit（ナンバー認識の `np1-control-plate.service`、OTAの見張り役 `np1-control-ota-guard.service` を含む）、管理対象のpostbootブロック、専用firewall設定、導入時に作成したnccアカウントを撤去します。ナンバーの記録・画像・発話用の音声とVOICEVOX APIキーは所有者のデータとして `state/plate/` に残ります。不要な場合は手動で削除してください。OTA抑止は管理記録に基づいて戻します。所有者の設定・資格情報・Tailscale state・復旧コピーは残します。SD録画やNASの既存ファイルは削除しません。

0.8.3以前では、初回導入が失敗した後の自動取り消しがOTAの管理記録を解除した時点で止まり、NP1CCのサービスが動いたまま残る場合がありました。その後の `--action uninstall` も `OTA_POLICY_UNMANAGED` で失敗します。この状態の端末では、修正後のビルドで `--action uninstall` を実行してください。解除済みの記録はそのまま残し、OTA設定は変更しません。

ホストから配備できない場合も、本体の `/overlay/owner-apps/np1-control/tools/` に復旧用スクリプトを保持します。rootシェルから `/bin/sh` で実行してください。

## 初期状態での再導入

所有者復旧方式は `--action rollback-owner-recovery` で専用サービスを止め、元の配備ディレクトリを `.removed-<UTC時刻>` に退避します。標準方式は `--action uninstall` 後も配備ディレクトリに所有者の設定を残すため、初回状態を再現する場合はroot ADBで退避先が未使用であることを確認し、`/overlay/owner-apps/np1-control` を同じ親ディレクトリの別名へ移します。どちらの方式でも録画と純正設定は引き続き使用できます。

アンインストール前の録画フックが `DriveRec` にロードされている場合は、録画が次のファイルに切り替わったことを確認してから本体を再起動し、純正録画と前方画像の更新を確認します。再起動の時点で書き込み中だった録画は、純正の動作として目次のない読めないファイルになります。その後、[導入手順](installation.md) の初回導入から進めてください。新しい設定を検証してから、必要な所有者設定だけを戻してください。

退避した配備ディレクトリは1つ約340MBあり、`/overlay`（約1.7GB、純正の `/etc` と `/data` も使用）を消費します。新しい導入を確認して不要になったら削除してください。`/overlay` が満杯になると導入も取り消しも途中で止まります。その場合は空きを作ってから、もう一度 `--action uninstall` を実行してください。
