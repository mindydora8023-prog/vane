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
}
