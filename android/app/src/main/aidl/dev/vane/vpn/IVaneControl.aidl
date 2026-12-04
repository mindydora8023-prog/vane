// The control surface the UI holds onto.
//
// It is deliberately read-mostly: the funnels that change state are actions on the
// service, not methods here, because starting a VPN needs the service to be running as a
// foreground service and stopping it must tear down the interface and the notification
// together. What the UI needs from a bound service is the answers to questions - where the
// API is, what token it wants, whether the tunnel is up - and one convenience to stop.
//
// Everything crosses as a String or a boolean. The Binder transaction limit is 1 MB, an
// exception is marshalled without a stack, and a parcelable would need its own class on
// both sides for no benefit.

package dev.vane.vpn;

interface IVaneControl {
    /** The local API's host:port, or "" before the core is up. */
    String getApiEndpoint();

    /** The bearer token that API requires, or "" before the core is up. */
    String getApiToken();

    /** Whether a TUN descriptor is currently in use. */
    boolean isVpnRunning();

    /** Why the last start or stop failed, or "" when it did not. */
    String getLastError();

    /** The resolvers the platform last reported, comma separated. */
    String getUnderlyingDns();

    /**
     * Stops the tunnel and the core.
     *
     * One-way: the caller cannot wait for the engine to unwind, and an exception from a
     * Binder call that outlived its process is meaningless.
     */
    oneway void stopVpn();

    /**
     * Rebuilds the tunnel in place, keeping the core and its API alive.
     *
     * This is what a saved split-tunnel list needs: addDisallowedApplication is only
     * consulted while the interface is being established, so a list edited during a
     * running VPN does nothing until the tunnel is torn down and built again. Rebuilding
     * here - rather than stopping the VPN and starting it from the UI - keeps the bearer
     * token, the event stream and the snapshot alive, so the page does not blink and the
     * user is not thrown back to a disconnected screen.
     *
     * One-way for the same reason as stopVpn: the work happens on the service's worker,
     * and a caller must not block the Binder thread waiting for the engine.
     */
    oneway void rebuildTunnel();
}
