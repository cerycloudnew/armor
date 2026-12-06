// Plugin web entry: mounts the dashboard into the host-provided container.
import { createSdkBridge } from './sdk';
import { createApp } from 'vue';
import Dashboard from './Dashboard.vue';

const bridge = createSdkBridge();
const root = bridge.mountRoot();
createApp(Dashboard).mount(root);
