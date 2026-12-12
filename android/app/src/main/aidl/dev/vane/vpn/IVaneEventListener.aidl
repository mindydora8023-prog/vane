package dev.vane.vpn;

oneway interface IVaneEventListener {
    void onVaneEvent(String eventType, String payloadJson);
}
