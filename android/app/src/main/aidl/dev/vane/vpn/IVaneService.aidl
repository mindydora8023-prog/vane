package dev.vane.vpn;

import dev.vane.vpn.IVaneEventListener;

interface IVaneService {
    String startVpn();
    String stopVpn();
    String rebuildTunnel();
    boolean isVpnRunning();
    String getSnapshotJson();
    String getTickJson();
    String invokeJson(String method, String payloadJson);
    void registerListener(IVaneEventListener listener);
    void unregisterListener(IVaneEventListener listener);
}
