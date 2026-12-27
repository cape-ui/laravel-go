# Requests from the browser

Cape sends every request through the client the frontend hands it. Routes in the `web` group
check the CSRF token, so that client has to carry it. Laravel puts the token in the
`XSRF-TOKEN` cookie.

With Inertia or any other Vue app, pass a client to the plugin:

```js
import { createHttpClient, cape } from '@cape-ui/cape-ui/vue';

const token = () => decodeURIComponent(document.cookie.match(/XSRF-TOKEN=([^;]+)/)?.[1] ?? '');

app.use(cape, { http: createHttpClient({ headers: () => ({ 'X-XSRF-TOKEN': token() }) }) });
```

With Laravel Islands, `withCape` does it:

```js
import { startVueIslands } from '@aaix/laravel-islands/vue';
import { withCape } from '@aaix/laravel-islands/cape';

startVueIslands(islands, { setup: withCape() });
```
