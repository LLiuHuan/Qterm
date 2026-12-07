export const productContent = {
  zh: {
    title: "连接之外，工作之内。",
    intro:
      "从找到一台主机，到完成一次远程工作。把真正需要的能力，留在同一个工作空间。",
    preview: "功能示意 · 示例数据",
    read: "了解功能",
    features: [
      {
        id: "hosts",
        icon: "hosts",
        tag: "HOST LIBRARY",
        title: "主机再多，也各有其位。",
        description:
          "按分组、标签和环境组织资产，快速找到目标主机与对应的连接配置。",
        guide: "introduce",
      },
      {
        id: "sessions",
        icon: "terminal",
        tag: "TERMINAL WORKSPACE",
        title: "多个会话，一个工作现场。",
        description:
          "标签与分屏并肩工作。在不同主机间切换时，保持眼前的操作上下文。",
        guide: "ssh",
      },
      {
        id: "files",
        icon: "files",
        tag: "SFTP",
        title: "命令与文件，不必来回切换。",
        description:
          "浏览本地与远端目录，管理传输队列；需要修改配置时，打开远程文本编辑器。",
        guide: "sftp",
      },
      {
        id: "desktop",
        icon: "desktop",
        tag: "REMOTE DESKTOP",
        title: "需要图形界面时，也能继续。",
        description:
          "为 RDP 与 VNC 配置远程桌面连接，与终端会话一起组织。可用性取决于平台与 helper。",
        guide: "rdp",
      },
    ],
    journeyTitle: "一次连接，该有的顺序。",
    journeyIntro:
      "以 SSH 为例，在初始化并解锁本地保险库后，从主机配置进入工作区。选择步骤查看对应的操作示意。",
    steps: [
      {
        label: "组织主机",
        eyebrow: "YOUR HOSTS, IN ORDER",
        title: "先找到，要去的那台主机。",
        description:
          "新建分组与主机，选择协议，保存地址、用户名及连接选项。日常连接从资产库开始。",
        detail: "可以按实际网络配置跳板链或代理；这里的地址仅用于说明。",
        guide: "quick-start",
      },
      {
        label: "核对身份",
        eyebrow: "VERIFY BEFORE CONNECTING",
        title: "确认连接，也确认对端身份。",
        description:
          "选择密码、私钥或 SSH Agent 等认证方式。首次连接时，核对主机指纹再决定是否信任。",
        detail: "示意中的确认不会保存凭据，也不会信任任何真实服务器。",
        guide: "ssh",
      },
      {
        label: "进入工作区",
        eyebrow: "ONE CONTINUOUS WORKSPACE",
        title: "终端在左，所需工具在手边。",
        description:
          "打开会话，通过侧边工具面板使用 SFTP、资源监控或其他能力。按任务需要使用标签与分屏。",
        detail: "工具入口随协议和连接状态变化；此处输出与文件均为示例。",
        guide: "sftp",
      },
      {
        label: "复用操作",
        eyebrow: "LESS REPETITION",
        title: "把重复操作，收进自己的习惯。",
        description:
          "保存常用快捷命令，检索会话历史，按需录制与回放终端。下次工作时，少一些重复准备。",
        detail: "选择下面的示例快捷命令，只会更新这块预览中的文本。",
        guide: "batch",
      },
    ],
    demo: "本地交互示意，非软件截图",
    next: "下一步",
    previous: "上一步",
    restart: "从头查看",
    guide: "查看相关指南",
    hostGroup: "开发环境",
    secondaryGroup: "远程桌面",
    selectedHost: "已选择主机",
    auth: "认证方式",
    fingerprint: "主机指纹",
    confirm: "模拟确认指纹",
    confirmed: "示意已确认",
    fingerprintNote: "示例指纹，不对应真实服务器",
    local: "本地资产",
    files: "远程文件",
    sample: "示例输出",
    shortcuts: "快捷命令",
    source: "基于 Go、Wails 与 Vue 构建。源码开放，工作空间留在你的桌面。",
    sourceLink: "查看 Qterm 源码",
  },
  en: {
    title: "Beyond the connection. Into your work.",
    intro:
      "From finding a host to getting work done. Keep the capabilities you need in one continuous workspace.",
    preview: "Interface illustrations · sample data",
    read: "Explore feature",
    features: [
      {
        id: "hosts",
        icon: "hosts",
        tag: "HOST LIBRARY",
        title: "Every host, in its place.",
        description:
          "Organize assets by group, tag and environment. Find the right destination and its connection settings.",
        guide: "introduce",
      },
      {
        id: "sessions",
        icon: "terminal",
        tag: "TERMINAL WORKSPACE",
        title: "Multiple sessions. One place to work.",
        description:
          "Keep tabs and splits side by side, preserving context as you move between hosts.",
        guide: "ssh",
      },
      {
        id: "files",
        icon: "files",
        tag: "SFTP",
        title: "Your commands and files, together.",
        description:
          "Browse local and remote directories, manage transfer queues and open configuration files in the remote text editor.",
        guide: "sftp",
      },
      {
        id: "desktop",
        icon: "desktop",
        tag: "REMOTE DESKTOP",
        title: "A graphical view when you need it.",
        description:
          "Organize RDP and VNC connections alongside terminal sessions. Availability depends on the platform and helper.",
        guide: "rdp",
      },
    ],
    journeyTitle: "A connection, in the right order.",
    journeyIntro:
      "An SSH walkthrough, after initializing and unlocking the local vault. Choose a step to explore the corresponding workflow.",
    steps: [
      {
        label: "Organize",
        eyebrow: "YOUR HOSTS, IN ORDER",
        title: "Start with the host you need.",
        description:
          "Create a group and host, choose the protocol, and save the address, username and connection options.",
        detail:
          "Configure jump hosts or proxies for your network. Addresses here are examples only.",
        guide: "quick-start",
      },
      {
        label: "Verify",
        eyebrow: "VERIFY BEFORE CONNECTING",
        title: "Check the connection. And the identity.",
        description:
          "Choose a password, private key or SSH Agent. Verify the host fingerprint on first connection before deciding to trust it.",
        detail:
          "This illustration does not save credentials or trust a real server.",
        guide: "ssh",
      },
      {
        label: "Work",
        eyebrow: "ONE CONTINUOUS WORKSPACE",
        title: "A terminal, with your tools nearby.",
        description:
          "Open a session and use SFTP, monitoring and other contextual tools. Arrange tabs and splits around the task.",
        detail:
          "Tools depend on protocol and connection state. Outputs and files here are samples.",
        guide: "sftp",
      },
      {
        label: "Reuse",
        eyebrow: "LESS REPETITION",
        title: "Keep the useful parts of your routine.",
        description:
          "Save quick commands, search session history and record or replay terminals when needed. Reduce repeated preparation.",
        detail:
          "Choose a sample quick command below. It only updates the text in this preview.",
        guide: "batch",
      },
    ],
    demo: "Local illustration, not a screenshot",
    next: "Next step",
    previous: "Previous",
    restart: "Start again",
    guide: "Read the related guide",
    hostGroup: "Development",
    secondaryGroup: "Remote desktops",
    selectedHost: "Selected host",
    auth: "Authentication",
    fingerprint: "Host fingerprint",
    confirm: "Simulate fingerprint confirmation",
    confirmed: "Illustration confirmed",
    fingerprintNote: "Example fingerprint; no real server",
    local: "Host library",
    files: "Remote files",
    sample: "Sample output",
    shortcuts: "Quick commands",
    source:
      "Built with Go, Wails and Vue. Open source, with a workspace on your desktop.",
    sourceLink: "Explore the Qterm source",
  },
};
