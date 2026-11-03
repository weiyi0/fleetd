import { viteBundler } from '@vuepress/bundler-vite'
import { defaultTheme } from '@vuepress/theme-default'
import { defineUserConfig } from 'vuepress'

const repo = 'weiyi0/fleetd'

const guide = (prefix) => [
  `${prefix}guide/`,
  `${prefix}guide/quick-start`,
  `${prefix}guide/server`,
  `${prefix}guide/machines`,
  `${prefix}guide/commands`,
  `${prefix}guide/updates`,
  `${prefix}guide/alerts`,
  `${prefix}guide/configuration`,
  `${prefix}guide/troubleshooting`,
]

export default defineUserConfig({
  base: '/fleetd/', // served from https://weiyi0.github.io/fleetd/
  bundler: viteBundler(),
  // README.md files in the repo are for GitHub; the site's pages live in guide/ and zh/.
  pagePatterns: ['**/*.md', '!.vuepress', '!node_modules', '!screenshots'],
  head: [['link', { rel: 'icon', href: '/fleetd/logo.svg' }]],

  locales: {
    '/': { lang: 'en-US', title: 'fleetd', description: 'Self-hosted fleet monitoring where a compromised server cannot run commands' },
    '/zh/': { lang: 'zh-CN', title: 'fleetd', description: '服务端被攻破也无法执行命令的自托管服务器管理工具' },
  },

  theme: defaultTheme({
    logo: '/logo.svg',
    repo,
    docsRepo: repo,
    docsBranch: 'main',
    docsDir: 'docs',
    locales: {
      '/': {
        selectLanguageName: 'English',
        navbar: [
          { text: 'Guide', link: '/guide/' },
          { text: 'Design', link: '/design.html' },
        ],
        sidebar: { '/guide/': guide('/'), '/design.html': ['/design.md'] },
        editLinkText: 'Edit this page on GitHub',
      },
      '/zh/': {
        selectLanguageName: '简体中文',
        selectLanguageText: '语言',
        navbar: [
          { text: '指南', link: '/zh/guide/' },
          { text: '设计', link: '/design.html' },
        ],
        sidebar: { '/zh/guide/': guide('/zh/') },
        editLinkText: '在 GitHub 上编辑此页',
        lastUpdatedText: '最后更新',
        contributorsText: '贡献者',
        tip: '提示',
        warning: '注意',
        danger: '警告',
        notFound: ['页面不存在'],
        backToHome: '返回首页',
        openInNewWindow: '在新窗口打开',
        toggleColorMode: '切换深色模式',
        toggleSidebar: '切换侧边栏',
      },
    },
  }),
})
