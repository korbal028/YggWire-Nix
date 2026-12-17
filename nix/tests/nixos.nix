{ yggwireModule, package }:
{ pkgs, ... }:
{
  name = "yggwire-nixos";

  nodes.machine = { ... }: {
    imports = [ yggwireModule ];
    services.yggwire = {
      enable = true;
      inherit package;
    };
    networking.networkmanager.enable = true;
    environment.systemPackages = [ pkgs.iproute2 ];
  };

  testScript = ''
    import json

    machine.start()
    machine.wait_for_unit("multi-user.target")
    machine.wait_for_unit("systemd-resolved.service")
    machine.succeed("systemctl start polkit.service")
    machine.wait_for_unit("polkit.service")
    machine.succeed("test -c /dev/net/tun")
    machine.succeed("getent group yggwire")
    machine.succeed("test -u /run/wrappers/bin/pkexec")
    machine.succeed("pkaction --action-id org.yggwire.vpn")
    machine.succeed("sysctl -n net.ipv4.conf.all.src_valid_mark | grep -x 1")

    # pkexec clears PATH. Exercise the installed helper with an empty
    # environment and a private config directory, without touching host DNS.
    response = machine.succeed(
        "printf '%s\\n' '{\"id\":1,\"op\":\"list\"}' | "
        "env -i HOME=/tmp/yggwire-test ${package}/libexec/yggwire-core"
    )
    assert json.loads(response)["data"]["profiles"] == []
    machine.succeed(
        "env QT_QPA_PLATFORM=offscreen XDG_CONFIG_HOME=/tmp/yggwire-gui "
        "${package}/bin/yggwire --smoke-test"
    )
    machine.succeed("test -s /tmp/yggwire-linux-preview.png")

    # Verify the system resolver accepts the exact link settings the backend
    # uses, without replacing the declaratively managed resolv.conf.
    resolver = machine.succeed("readlink -f /etc/resolv.conf").strip()
    machine.succeed("ip tuntap add dev yggwire0 mode tun")
    machine.succeed("ip link set yggwire0 up")
    machine.succeed("resolvectl dns yggwire0 10.89.0.1")
    machine.succeed("resolvectl domain yggwire0 '~.'")
    machine.succeed("resolvectl default-route yggwire0 yes")
    machine.succeed("resolvectl dns yggwire0 | grep -F 10.89.0.1")
    machine.succeed("resolvectl domain yggwire0 | grep -F '~.'")
    assert machine.succeed("readlink -f /etc/resolv.conf").strip() == resolver
    machine.succeed("test ! -e /etc/.yggwire-resolv.conf.original")
    machine.succeed("resolvectl revert yggwire0")
    machine.succeed("ip link delete yggwire0")
    machine.fail("resolvectl status yggwire0")
  '';
}
