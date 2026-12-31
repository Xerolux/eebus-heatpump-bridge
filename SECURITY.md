# Security

Use [private vulnerability reporting](https://github.com/Xerolux/eebus-heatpump-bridge/security/advisories/new) for suspected security issues on main. Include reproduction steps and the commit ID. Omit keys, certificates, tokens, addresses and plant identifiers.

Keep the bridge on a trusted network. Use a dedicated test identity and isolated network for LPC. Never pair the simulator with a utility control box. Its acknowledgements describe simulated power only. Experimental lpc_control can stop a real compressor. Use only a supervised test network, direct HTTPS and two separate private keys. Revoke the control key and verify 4108 locally if you lose control of the client. Never publish configuration, control keys or certificate private keys.

Run the Supervisor app as a non-root user where the Supervisor supports it. The app and its bridge child currently run as root. Before changing `addon/config.yaml`, check on a Supervisor that `/data` is writable and that `openssl` can create the client identity under the chosen UID.
