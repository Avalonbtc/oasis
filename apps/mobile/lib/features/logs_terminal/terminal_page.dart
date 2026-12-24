import 'dart:async';
import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:web_socket_channel/web_socket_channel.dart';
import 'package:xterm/xterm.dart';

import '../../core/theme.dart';
import '../../widgets/oasis_glass_motion.dart';

/// Interactive xterm.dart terminal with a mobile shortcut toolbar (ESC/TAB/CTRL/arrows).
class TerminalPage extends StatefulWidget {
  final String wsUrl;
  final String accessToken;

  const TerminalPage({
    super.key,
    required this.wsUrl,
    required this.accessToken,
  });

  @override
  State<TerminalPage> createState() => _TerminalPageState();
}

class _TerminalPageState extends State<TerminalPage> {
  final Terminal _terminal = Terminal(maxLines: 5000);
  WebSocketChannel? _channel;
  StreamSubscription<dynamic>? _sub;

  @override
  void initState() {
    super.initState();
    _channel = WebSocketChannel.connect(Uri.parse(widget.wsUrl));
    // Authenticate using first frame (never pass tokens/CSRF in URL query parameters).
    _channel!.sink.add(jsonEncode({'type': 'auth', 'token': widget.accessToken}));

    _terminal.onOutput = (data) => _channel?.sink.add(utf8.encode(data));
    _terminal.onResize = (w, h, pw, ph) {
      _channel?.sink.add(jsonEncode({'type': 'resize', 'cols': w, 'rows': h}));
    };
    _sub = _channel!.stream.listen(
      (event) {
        if (event is List<int>) {
          _terminal.write(utf8.decode(event, allowMalformed: true));
        } else if (event is String) {
          _terminal.write(event);
        }
      },
      onError: (Object err) {
        _terminal.write('\r\n[连接异常：$err]\r\n');
      },
      onDone: () {
        _terminal.write('\r\n[终端连接已关闭]\r\n');
      },
    );
  }

  @override
  void dispose() {
    _terminal.onOutput = null;
    _terminal.onResize = null;
    _sub?.cancel();
    _sub = null;
    _channel?.sink.close();
    _channel = null;
    super.dispose();
  }

  void _sendRaw(String seq) => _channel?.sink.add(utf8.encode(seq));

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    return OasisSubPageScaffold(
      backgroundColor: c.bg,
      title: const Text('交互终端'),
      body: Column(
        children: [
          Expanded(child: TerminalView(_terminal, autofocus: true)),
          Container(
            decoration: BoxDecoration(
              color: c.surface,
              border: Border(top: BorderSide(color: c.borderSubtle)),
            ),
            padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 7),
            child: SafeArea(
              top: false,
              child: SingleChildScrollView(
                scrollDirection: Axis.horizontal,
                child: Row(
                  children: [
                    _keyBtn(c, 'ESC', '\x1b'),
                    _keyBtn(c, 'TAB', '\t'),
                    _keyBtn(c, 'CTRL+C', '\x03'),
                    _keyBtn(c, 'CTRL+D', '\x04'),
                    _keyBtn(c, '↑', '\x1b[A'),
                    _keyBtn(c, '↓', '\x1b[B'),
                    _keyBtn(c, '←', '\x1b[D'),
                    _keyBtn(c, '→', '\x1b[C'),
                  ],
                ),
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget _keyBtn(OasisColors c, String label, String seq) => Padding(
        padding: const EdgeInsets.only(right: 6),
        child: ActionChip(
          backgroundColor: c.surface2,
          side: BorderSide(color: c.border),
          label: Text(
            label,
            style: OasisTheme.monoStyle.copyWith(fontSize: 11.5, color: c.text),
          ),
          onPressed: () => _sendRaw(seq),
        ),
      );
}
