package dev.vane.vpn;

import dev.vane.vpn.IVaneEventListener;

interface IVaneEngineService {
    String getSnapshotJson();
    String getTickJson();
    String invokeJson(String method, String payloadJson);
    String rebuildTunnel();
    void registerListener(IVaneEventListener listener);
    void unregisterListener(IVaneEventListener listener);
}
