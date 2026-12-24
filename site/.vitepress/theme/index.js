import DefaultTheme from 'vitepress/theme-without-fonts'
import Layout from './Layout.vue'
import KeyFilter from './KeyFilter.vue'
import SearchOpen from './SearchOpen.vue'
import './style.css'

export default {
  extends: DefaultTheme,
  Layout,
  enhanceApp({ app }) {
    app.component('KeyFilter', KeyFilter)
    app.component('SearchOpen', SearchOpen)
  },
}
