# Nabu Chrome Pilot

Load the extension directory on the Chrome extensions page in Developer mode. Choose a regular webpage, then open the Nabu toolbar icon. The popup provides page navigation, zoom, text search, element highlighting and one-at-a-time clicks and edits. It supports English and Persian. No build or server is needed for these controls.

## Local voice and MCP

In the installed Windows or macOS Nabu Pilot beta 8, open Chrome bridge settings and choose Enable. The Windows setup dialog also offers this option. The corresponding native host name is com.nabuxai.pilot. This is a local, per-user registration for the unpacked extension with ID lielllmijckbcdpdgmmpblchcfifddkg. Use the same menu to remove the registration. Disconnect first.

Choose **Connect Pilot** inside the extension to allow local voice commands and local standard-input MCP clients. Say “Chrome scroll down” or “کروم پیدا کن قیمت”. Use **Copy Chrome MCP config** in the Pilot indicator menu to configure a trusted client. The tool is called chrome_pilot. Start with the controls operation, then use a returned reference. Clicking and editing require a separate decision from the extension icon. The badge shows ! when a request is waiting. A request expires after 30 seconds. Navigation may disconnect the tool before it can report whether a page changed. Check the result before repeating an action.

## Boundaries

The extension uses activeTab and scripting for the selected top-level web document, storage for the connection, review state and language, and nativeMessaging for the optional local bridge. No debugging, all-sites or background microphone permission is requested. Incognito tabs, browser settings, downloads initiated by explicit download links and cross-origin frames are outside the supported controls. A connection lasts at most 15 minutes and is revoked on tab change or navigation. A local browser session is independent of the desktop microphone and Nabu Commander Cloud.

Only connect a site you trust. Other processes in the same signed-in OS account can access the local bridge while connected. The snapshot and control list can include private information. Filtering of sensitive fields is best effort. Data returned through MCP goes to the client chosen by the user. Treat page content as untrusted. Disconnect from the popup to end sharing. The helper temporarily stages requests and responses under ~/.nabu-pilot-chrome and removes them on completion or expiry.

Run node chrome/test.mjs from the repository root with Node 22 or later for the mock Chrome tests. From ink, run python -m unittest test_chrome_link to exercise native framing with a local MCP client. The mock tests do not replace validation in a real Chrome installation.
