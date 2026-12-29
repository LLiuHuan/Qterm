<p align="center">
  <img src="frontend/public/qterm-icon.png" width="96" alt="Qterm のアイコン" />
</p>

<h1 align="center">Qterm</h1>

<p align="center">ターミナル、ファイル転送、リモートデスクトップ、日々の運用を 1 つのワークスペースにまとめます。</p>

<p align="center">
  <a href="README.md">简体中文</a> ·
  <a href="README.zh-TW.md">繁體中文</a> ·
  <a href="README.en.md">English</a> ·
  <strong>日本語</strong> ·
  <a href="README.ko.md">한국어</a> ·
  <a href="README.fr.md">Français</a> ·
  <a href="README.ru.md">Русский</a>
</p>

Qterm は **Go、Wails v3、Vue 3、TypeScript** で構築したデスクトップ接続管理ツールで、macOS、Windows、Linux に対応しています。ホスト資産を起点に、マルチタブと分割ペインのワークスペースでサーバーやデバイスに接続し、右側のツールパネルからファイル操作、リソース監視、コンテナ管理、AI アシスタントの利用まで行えます。

インターフェースは简体中文、繁體中文、English、Français、日本語、한국어、Русский の 7 言語に対応しています。

## スクリーンショット

**ターミナル、SFTP、右クリックメニュー**

![ターミナル、SFTP、右クリックメニュー](public/img_3.png)

<details>
<summary>分割ペインとカスタム背景</summary>

![分割ペインとカスタム背景](public/img_4.png)

</details>

<details>
<summary>ライトテーマとダークテーマ</summary>

**ライトテーマのホーム画面**

![ライトテーマのホーム画面](public/img.png)

**ダークテーマのホーム画面**

![ダークテーマのホーム画面](public/img_2.png)

</details>

<details>
<summary>アプリ設定</summary>

![アプリ設定](public/img_1.png)

</details>

## 機能概要

### ホストと接続

- **統合アセットライブラリ**：ホストと入れ子になったグループを管理し、検索、タグ、メモ、カスタムアイコンと色、サイドバーと全画面のアセットビューに対応します。
- **複数の接続方式**：SSH、Telnet、シリアル、RDP、VNC に対応し、ローカルシェルも開けます。
- **SSH 認証**：パスワード、秘密鍵、SSH Agent、対話型認証、さらに OTP エントリを紐づけた二要素認証の設定に対応します。
- **複雑なネットワーク経路**：SSH 踏み台チェーン、SOCKS5 / HTTP プロキシ。プロキシ設定は再利用でき、RDP と VNC でも踏み台やプロキシ経路を設定できます。
- **接続オプション**：プロトコルごとにターミナル、エンコーディング、キープアライブ、ログイン後のコマンド、SFTP、リモートデスクトップのパラメーターを設定できます。

### ターミナルワークスペース

- マルチセッションのタブ、タブのロックと名前変更、ドラッグによる並べ替え、分割ペイン、セッションウィンドウの切り離しと復帰。
- ターミナル内検索、正規表現で設定できるキーワード強調、コマンド履歴、補完、グループ化したクイックコマンド。
- 設定可能な複数行貼り付けの確認、一括コマンド、右クリックの動作、フォント、カーソル、スクロールバッファー、描画方式。
- セッション履歴とメモ、ターミナル録画、再生、エクスポート。
- ライト / ダークテーマ、ターミナルの配色、背景画像、インターフェースの拡大縮小。

### ファイルと運用

- **SFTP**：ローカルとリモートのディレクトリ閲覧、アップロードとダウンロード、ドラッグ＆ドロップ転送、転送キュー、進捗とキャンセル、上書き確認、ディレクトリ追従。
- **リモートテキスト編集**：内蔵エディターでリモートファイルを開いて編集し、保存時にファイル変更の競合を処理します。
- **ポート転送**：ローカル転送、リモート転送、動的 SOCKS 転送に対応し、グループと稼働状態を管理できます。
- **リソース監視**：CPU、メモリ、ディスク、ネットワークなどの指標と履歴グラフを表示します。利用できる指標はリモート環境によって異なります。
- **プロセスとサービス**：プロセスを表示し、対応システムではサービスを管理してログを確認できます。
- **Docker**：現在の SSH セッション経由でリモートのコンテナ、イメージ、ボリューム、ネットワークを管理し、リソースの詳細とコンテナログを表示します。
- **tmux セッション**：リモートの tmux セッションを一覧・作成・終了できます。「接続」は `tmux attach` を現在のターミナルに書き込み、切断してもセッションは残ります。
- **認証ツール**：TOTP / HOTP エントリを管理し、`otpauth://` や QR コードから取り込み、ワンタイムコードの表示、コピー、QR コード表示を行えます。

### AI アシスタント

ワークスペース内でストリーミング対話を行い、選択したターミナル、ホスト、その他のコンテキストを踏まえて問題を分析し、Agent ツールによるタスク実行を支援します。

- 複数のモデルプロバイダー、サービスアドレス、モデル、API Key を設定でき、接続プレビューに対応します。
- OpenAI Chat Completions、OpenAI Responses、Anthropic Messages のプロトコル形式に対応します。互換サービスの実際の機能はその実装に依存します。
- セッション履歴、Markdown / コード / 数式の表示、コマンド承認、Agent の動作設定に対応します。
- Agent のコマンドはローカルの安全ポリシーと承認設定に従って実行されます。ネイティブなツール呼び出しは OpenAI Chat Completions と Anthropic に対応し、Responses は互換のフォールバックを使用します。

AI を使用する前に、モデルサービスをご自身で設定してください。コンテキストに含めた内容は設定したサービスへ送信されるため、実際のデータ範囲に応じてコンテキストを選択してください。

## 画面と操作の入口

| 画面 / 領域                    | できること                                                                                                                                        |
| ------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------- |
| アセットライブラリとサイドバー | ホストの検索と整理、グループ管理、接続の開始、既存設定のインポート                                                                                |
| ホストエディター               | プロトコルごとにアドレス、認証、踏み台 / プロキシ、詳細な接続パラメーターを設定                                                                   |
| セッション作業領域             | ターミナルやリモートデスクトップを使い、タブの切り替え、分割ペイン、ウィンドウの切り離しを行う                                                    |
| 右側のツールパネル             | リソース監視、プロセス、サービス、Docker、tmux セッション、SFTP、クイックコマンド、コマンド履歴、ポート転送、認証、テーマ、AI アシスタントを開く  |
| 設定 → 管理                    | 認証情報、フィンガープリント、プロキシ、ポート転送、クイックコマンド、セッション履歴、ターミナル録画                                              |
| 設定 → 環境設定                | アプリケーション、外観、ターミナル、リモートデスクトップ、キーワード強調、認証情報の候補表示、ショートカット、AI アシスタント、このアプリについて |
| 設定 → このアプリについて      | バージョンと更新の確認、インポート / エクスポートなどの入口                                                                                       |

ツールパネルの内容はセッションの種類と接続状態に応じて表示されます。たとえば Docker には接続済みの SSH セッションとリモート側の Docker 環境が必要です。

## インストール

インストール用ファイルは [GitHub Releases](https://github.com/LLiuHuan/Qterm/releases) で公開しています。対象バージョンの **Assets** を展開し、OS とプロセッサのアーキテクチャに合うファイルをダウンロードしてください。`Source code` はソースコードのアーカイブであり、インストーラーではありません。

| デバイス                                         | アーキテクチャ |
| ------------------------------------------------ | -------------- |
| Apple Silicon Mac（M シリーズ）                  | `arm64`        |
| Intel Mac                                        | `amd64`        |
| Intel / AMD の 64 ビット Windows または Linux PC | `amd64`        |
| ARM64 Windows PC または ARM64 Linux デバイス     | `arm64`        |

Windows は「設定 → システム → バージョン情報」のシステムの種類、macOS は「この Mac について」のチップで確認できます。Linux では `uname -m` を実行し、`x86_64` なら `amd64`、`aarch64` なら `arm64` を選びます。32 ビット版は提供していません。

**クラウドストレージからのダウンロード**

GitHub Releases のほか、以下のクラウドストレージからもダウンロードできます。

- **Lanzou Cloud ポータブル版**：<https://wwama.lanzoum.com/b011modu7a>（パスワード：`bwit`）
- **Baidu Cloud ポータブル版**：<https://pan.baidu.com/s/1qOHP_macEy3h7VE-HE_pwg?pwd=y9hs>（抽出コード：`y9hs`）
- **Baidu Cloud フル版**：<https://pan.baidu.com/s/1WJiutlBo0NDJczC2Clr-0Q?pwd=dgh5>（抽出コード：`dgh5`）

### macOS

macOS 12 Monterey 以降が必要です。

**Homebrew でインストール**

[Homebrew](https://brew.sh/) をインストールした後、Qterm の Tap を追加してアプリをインストールします。

```sh
brew tap lliuhuan/tap
brew install --cask lliuhuan/tap/qterm
```

Homebrew は Mac のプロセッサに応じて Apple Silicon（arm64）または Intel（amd64）版を自動選択します。インストール後は「アプリケーション」から Qterm を開くか、次を実行します。

```sh
open /Applications/Qterm.app
```

新しいバージョンへの更新：

```sh
brew update
brew upgrade --cask lliuhuan/tap/qterm
```

- 現在の macOS 版は ad-hoc 署名を使用し、Apple の公証は受けていません。初回起動がブロックされた場合は「システム設定 → プライバシーとセキュリティ」で起動を許可してください。
- 手動インストール済みの場合、Homebrew がアプリの存在を通知することがあります。アプリを終了し、Finder で既存の `/Applications/Qterm.app` を別のフォルダに移して保管してからインストールしてください。Qterm のユーザーデータを削除する必要はありません。

**手動インストール**

1. `qterm-darwin-arm64.dmg`（Apple Silicon）または `qterm-darwin-amd64.dmg`（Intel）をダウンロードします。
2. DMG をダブルクリックして開き、`Qterm.app` を「アプリケーション」にドラッグします。
3. 「アプリケーション」から起動します。初回起動時のセキュリティ通知は上記の手順で対応してください。

同じアーキテクチャの `.zip` をダウンロードし、展開した `Qterm.app` を「アプリケーション」に移すこともできます。手動で更新する場合は Qterm を終了してから、新しいアプリで古いアプリを置き換えてください。

### Windows

**インストーラー版**

1. `qterm-windows-amd64-setup.exe` をダウンロードします。ARM64 デバイスでは `qterm-windows-arm64-setup.exe` を選んでください。
2. ダブルクリックして実行し、ウィザードでインストール先を選んで完了します。管理者権限の確認が表示された場合は承認してください。
3. スタートメニューまたはデスクトップのショートカットから Qterm を起動します。

Qterm には **Microsoft Edge WebView2 Runtime** が必要です。インストーラーはランタイムの有無を確認し、不足していればインストールを試みます。自動インストールが失敗した場合やオフライン環境では、[Microsoft WebView2 公式ページ](https://developer.microsoft.com/en-us/microsoft-edge/webview2/) から Evergreen Standalone Installer の x64 または ARM64 版を選び、インストールしてから Qterm を起動してください。

**ZIP 版**

`qterm-windows-amd64.zip` または `qterm-windows-arm64.zip` をダウンロードし、書き込み可能なフォルダにすべて展開してから `qterm.exe` を実行します。ZIP 版にも WebView2 Runtime が必要です。圧縮ファイルのプレビュー内から直接実行しないでください。

更新する際はアプリを終了してから新しいインストーラーを実行します。ZIP 版の場合は新しいファイルを展開し、古いプログラムを置き換えます。

### Linux

グラフィカルなデスクトップセッションと、配布パッケージに対応した GTK / WebKitGTK ランタイムライブラリが必要です。現在のパッケージは **GTK 4 と WebKitGTK 6.0** を依存関係として指定しています。古いディストリビューションでは依存関係を満たせない場合があり、CPU アーキテクチャの一致だけで互換性を判断することはできません。

以下は `amd64` の例です。ARM64 デバイスではファイル名の `amd64` を `arm64` に置き換えてください。Releases からダウンロードした後、そのフォルダで対応するコマンドを実行します。

**Debian / Ubuntu：DEB パッケージ**

`qterm-linux-amd64.deb` をダウンロードし、APT で依存関係を解決してインストールします。

```sh
sudo apt update
sudo apt install ./qterm-linux-amd64.deb
```

アプリケーションメニューから起動するか、ターミナルで `lliuhuan-qterm` を実行してください。以降の更新時は新しい DEB をダウンロードし、同じインストールコマンドを実行します。新しい内部パッケージ名は `lliuhuan-qterm` です。Debian の `qterm` は別の BBS クライアントです。旧公式 DEB からの移行時は [移行手順](README.en.md#linux) に従い、パッケージの識別情報を確認するまで `qterm` を削除しないでください。

**Fedora / RHEL 系：RPM パッケージ**

必要なランタイムライブラリを提供するディストリビューションで、`qterm-linux-amd64.rpm` をダウンロードしてインストールします。

```sh
sudo dnf install ./qterm-linux-amd64.rpm
```

アプリケーションメニューから起動するか、`qterm` を実行してください。更新時は新しい RPM を使って次を実行します。

```sh
sudo dnf upgrade ./qterm-linux-amd64.rpm
```

依存関係の不足が報告された場合は、ディストリビューションのリポジトリに必要なバージョンがあるかを確認してください。依存関係を無視して強制インストールしないでください。古い CentOS / RHEL での互換性は保証していません。

**AppImage**

`qterm-linux-amd64.AppImage` をダウンロードし、実行権限を付けて起動します。

```sh
chmod +x qterm-linux-amd64.AppImage
./qterm-linux-amd64.AppImage
```

FUSE が見つからない場合は、ディストリビューションに応じた FUSE ランタイムライブラリをインストールするか、DEB / RPM パッケージを使用してください。AppImage もあらゆる古いディストリビューションでの動作を保証するものではありません。更新時はアプリを終了して、新しくダウンロードしたファイルを使用します。

**tar.gz 版**

`qterm-linux-amd64.tar.gz` をダウンロードし、展開して実行します。

```sh
tar -xzf qterm-linux-amd64.tar.gz
chmod +x qterm
./qterm
```

このアーカイブはプログラム本体のみを提供し、システムライブラリやアプリケーションメニュー項目はインストールしません。更新時はアプリを終了し、新しいアーカイブを展開してプログラムを置き換えます。

## はじめかた

1. アプリを起動し、案内に従ってローカル保管庫を初期化するかロックを解除します。
2. グループとホストを新規作成し、プロトコルを選んで接続情報を入力します。既存クライアントからホストをインポートすることもできます。
3. SSH ホストにはパスワード、秘密鍵、SSH Agent のいずれかを設定します。初回接続時はホストのフィンガープリントを確認して承認してください。
4. ホストセッションを開き、右側から必要なツールを選びます。AI を使う場合は、先に「設定 → AI アシスタント」でモデルサービスを設定します。
5. 設定で外観、ターミナル、ショートカット、録画、ファイル転送の環境設定を調整します。

### 設定の移行

OpenSSH 設定、PuTTY、Xshell、Termius、SecureCRT、MobaXterm、WindTerm、FinalShell、Electerm、JSON セッションファイルなどのインポート入口を用意し、Qterm リソースバックアップのインポートとエクスポートにも対応します。

インポート時はまずスキャンしてプレビューし、必要な項目を選択します。移行できるプロトコル、認証情報、詳細オプションはインポート元によって異なり、元のクライアント設定の完全なコピーとはみなせません。マスターパスワードやシステムの認証情報へのアクセスに追加の入力が必要な場合もあります。

### ローカルデータと認証情報

ホスト、グループ、履歴などのデータはローカルの SQLite に保存し、秘密情報は暗号化された保管庫で管理します。保管庫は AES-256-GCM を使用し、マスターパスワードの保護には Argon2id による派生を用います。鍵の調整と復元パッケージの入口も用意しています。SSH の初回接続ではホスト鍵の確認が必要で、信頼したフィンガープリントは設定から管理できます。

## ローカル開発

### 環境の準備

| ツール                         | 現在のプロジェクト基準                                                                                                     |
| ------------------------------ | -------------------------------------------------------------------------------------------------------------------------- |
| Go                             | 1.26.0、または `go.mod` と互換性のあるバージョン                                                                           |
| Node.js                        | 22.22.2+ の 22.x、または 24.15.0+ の 24.x。固定した依存関係の engines 要件を満たす必要があります                           |
| npm                            | 固定されたフロントエンド依存関係をインストール                                                                             |
| Wails CLI                      | v3.1.0（Go モジュールのバージョンと一致させる）                                                                            |
| プラットフォームツールチェーン | macOS は Xcode Command Line Tools が必要です。その他のプラットフォームは対応するネイティブビルド依存関係を用意してください |

リポジトリのルートで実行します：

```sh
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
npm --prefix frontend ci
wails3 doctor
wails3 task dev
```

Go の実行ファイルディレクトリを `PATH` に追加してください。`wails3 task dev` は `build/config.yml` を使用し、フロントエンドの既定ポートは `9245` です。

フロントエンドのみをプレビューする場合（ブラウザーで `http://127.0.0.1:9245` を開きます。この場合インメモリゲートウェイを使用するため、実際の SSH / SFTP 機能はありません）：

```sh
npm --prefix frontend run dev
```

### チェックとビルド

```sh
# ローカルの完全なチェック：Go のフォーマット、テスト、vet。フロントエンドのフォーマット、lint、型、ユニットテスト、ビルド、E2E
wails3 task check

# 現在のプラットフォームのアプリをビルド
wails3 build

# 現在のプラットフォームのインストール / 配布物を生成
wails3 package
```

完全なチェックにはリポジトリ内のテストファイルと Playwright のブラウザー環境が必要です。コードのみのスナップショットには完全なテストゲートは含まれません。必要に応じて E2E 用のブラウザーをインストールします：

```sh
cd frontend
npx playwright install chromium
```

### 6 プラットフォームのポータブルパッケージ

**macOS** のリポジトリルートで実行します：

```sh
# 計画のみを出力
wails3 task release:all DRY_RUN=true

# 実際にビルド
wails3 task release:all
```

Go、Node.js/npm、Wails CLI、Xcode Command Line Tools、起動済みの Docker Desktop が必要です。初回実行時は Linux 向けクロスコンパイルイメージをビルドするため、ネットワーク接続が必要です。

成果物は `bin/releases/` 配下の新しいディレクトリに出力され、macOS / Windows の ZIP、Linux の tar.gz、すべて成功した場合に生成される `SHA256SUMS` が含まれます。このコマンドは自動アップロードを行わず、DMG、NSIS、deb、rpm も生成しません。

リポジトリには GitHub Actions の Release ワークフローもあり、バージョンタグに応じて 6 種類のターゲットをビルドして検証ファイルをまとめます。ワークフローの実際の runner での検証はまだ完了していません。

### コミット規約

コミットメッセージは Conventional Commits（`<type>(<scope>): <subject>`）を使用し、commitlint で検証し、czg で生成します：

```sh
npm install        # 初回：czg / commitlint / husky をインストールし、commit-msg フックを設定
npm run commit     # コミットメッセージを対話的に生成
```

- **type**：`feat`、`fix`、`docs`、`style`、`refactor`、`perf`、`test`、`build`、`ci`、`chore`、`revert`、`wip`、`workflow`、`types`、`release`。
- **scope**：`internal/*` と `frontend/src/features/*` のディレクトリ名がそのまま選択可能な scope になり、さらに `project`、`deps`、`build`、`ci`、`release`、`docs`、`scripts`、`i18n`、`ui`、`other` があります。省略も可能です。
- **header は最大 108 文字**、subject は空にできません。ルールを満たさないコミットは拒否されます。

ルールの詳細は `docs/development/commit-convention.md` を参照してください（このディレクトリは内部リポジトリのみに保持されます）。

## 技術とディレクトリ

| 部分                             | 技術                                                         |
| -------------------------------- | ------------------------------------------------------------ |
| デスクトップコンテナー           | Wails v3.1.0、Go                                             |
| フロントエンド                   | Vue 3、TypeScript、Vite、Tailwind CSS、Reka UI               |
| ターミナルとリモートデスクトップ | xterm.js、noVNC、FreeRDP helper                              |
| エディター                       | CodeMirror、Monaco Editor                                    |
| ストレージと暗号化               | SQLite、AES-256-GCM、Argon2id                                |
| 品質チェック                     | Go test / vet、Vitest、Playwright、ESLint、Prettier、vue-tsc |

```text
main.go                  アプリのエントリとリソースの埋め込み
internal/app/            Wails Facade、組み立て、ウィンドウとランタイムのブリッジ
internal/                ホスト、セッション、ターミナル、SFTP、AI などの機能と基盤
frontend/src/app/        アプリシェルとウィンドウのエントリ
frontend/src/features/   機能ごとに整理した画面、パネル、状態ロジック
frontend/src/services/   フロントエンドゲートウェイとランタイムサービスのラッパー
frontend/src/components/ 共通コントロール、レイアウト、ダイアログ、ワークスペースのコンポーネント
frontend/src/locales/    7 言語のインターフェース文言
frontend/bindings/       生成された Wails TypeScript バインディング
build/                   プラットフォーム別のビルド設定とリリーススクリプト
tools/                   RDP helper のソース、OTP のローカルテスト用フィクスチャ
Taskfile.yml             開発、検証、ビルドのタスク入口
```

ディレクトリの詳しい役割は [`internal/README.md`](internal/README.md) と [`frontend/README.md`](frontend/README.md) を参照してください。
