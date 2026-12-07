export const homeContent = {
  zh: {
    faqs: [
      {
        question: "Qterm 支持哪些系统？",
        answer:
          "提供 macOS、Windows 与 Linux 的 x64 / ARM64 发布包。macOS 需 12 或更新版本；Windows 需 WebView2；Linux 需匹配的 GTK / WebKitGTK 运行库。",
      },
      {
        question: "支持哪些远程连接？",
        answer:
          "支持 SSH、Telnet、串口、RDP、VNC 和本地 Shell。远程桌面能力取决于平台构建与 helper。",
      },
      {
        question: "如何添加 SSH 主机？",
        answer:
          "新建主机，填写地址、端口、用户名和认证方式；首次连接时核对主机指纹。",
      },
      {
        question: "可以管理远程文件吗？",
        answer:
          "支持 SFTP 目录浏览、上传下载、传输队列、进度与取消，并提供远程文本编辑。",
      },
      {
        question: "可以自定义界面吗？",
        answer:
          "支持深浅界面、终端配色、字体、背景和布局设置。下方主题预览使用真实内置配色值。",
      },
      {
        question: "如何反馈问题？",
        answer:
          "通过 LLiuHuan/Qterm 的 GitHub Issues 反馈；请先遮挡截图或日志中的敏感信息。",
      },
    ],
  },
  en: {
    faqs: [
      {
        question: "Which systems does Qterm support?",
        answer:
          "macOS, Windows and Linux releases are available for x64 and ARM64. macOS requires 12 or later, Windows requires WebView2, and Linux requires compatible GTK/WebKitGTK libraries.",
      },
      {
        question: "Which protocols are supported?",
        answer:
          "SSH, Telnet, serial, RDP, VNC and local shells. Remote desktop availability depends on the platform build and helper.",
      },
      {
        question: "How do I add an SSH host?",
        answer:
          "Create a host with its address, port, username and authentication method. Verify the host fingerprint on first connection.",
      },
      {
        question: "Can I manage remote files?",
        answer:
          "SFTP includes directory browsing, uploads/downloads, queues, progress and cancellation, plus a remote text editor.",
      },
      {
        question: "Can I customize the interface?",
        answer:
          "Configure light/dark appearance, terminal colors, fonts, backgrounds and layouts. Theme previews use actual built-in palette values.",
      },
      {
        question: "How do I report an issue?",
        answer:
          "Use GitHub Issues in LLiuHuan/Qterm. Redact sensitive information from screenshots and logs first.",
      },
    ],
  },
};
