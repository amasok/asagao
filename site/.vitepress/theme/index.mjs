import { h } from 'vue'
import DefaultTheme from 'vitepress/theme-without-fonts'
import Breadcrumb from './Breadcrumb.vue'
import HomePage from './HomePage.vue'
import ImageZoom from './ImageZoom.vue'
import MermaidChart from './MermaidChart.vue'
import RowFilter from './RowFilter.vue'
import './style.css'

export default {
  extends: DefaultTheme,
  Layout: () =>
    h(DefaultTheme.Layout, null, {
      'doc-before': () => h(Breadcrumb),
      'layout-bottom': () => h(ImageZoom),
    }),
  enhanceApp({ app }) {
    app.component('HomePage', HomePage)
    app.component('MermaidChart', MermaidChart)
    app.component('RowFilter', RowFilter)
  },
}
