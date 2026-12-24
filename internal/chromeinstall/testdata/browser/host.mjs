// What Chrome starts in the place of `yugao chrome host` in the tests: it passes the messages
// (4 bytes of length, then JSON) on to the test's socket as lines, and back.
import net from 'node:net';

const s = net.connect(process.argv[2]);
s.on('error', () => process.exit(1)).on('close', () => process.exit(0));

let rest = Buffer.alloc(0);
process.stdin.on('data', d => {
  rest = Buffer.concat([rest, d]);
  while (rest.length >= 4 && rest.length >= 4 + rest.readUInt32LE(0)) {
    const n = rest.readUInt32LE(0);
    s.write(`${rest.subarray(4, 4 + n).toString()}\n`);
    rest = rest.subarray(4 + n);
  }
}).on('end', () => process.exit(0));

let lines = '';
s.setEncoding('utf8').on('data', d => {
  const all = (lines + d).split('\n');
  lines = all.pop();
  for (const l of all) {
    const b = Buffer.from(l), n = Buffer.alloc(4);
    n.writeUInt32LE(b.length);
    process.stdout.write(Buffer.concat([n, b]));
  }
});
