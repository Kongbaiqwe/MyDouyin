; Read the release version from the committed mygo configuration.
!searchparse /file "${__FILEDIR__}\..\mygo.json" `"version": "` MYDOUYIN_VERSION `"`

VIProductVersion "${MYDOUYIN_VERSION}.0"
VIAddVersionKey "ProductName" "MyDouyin"
VIAddVersionKey "FileDescription" "MyDouyin Setup"
VIAddVersionKey "FileVersion" "${MYDOUYIN_VERSION}"
VIAddVersionKey "ProductVersion" "${MYDOUYIN_VERSION}"
