// The generated reviewer archive contains every input, including a build-only parser.
import {readFileSync, writeFileSync, mkdirSync, copyFileSync} from 'node:fs';
import {execFileSync} from 'node:child_process';
import {fileURLToPath} from 'node:url';
import {createHash} from 'node:crypto';
process.chdir(fileURLToPath(new URL('.',import.meta.url)));
const digest=file=>createHash('sha256').update(readFileSync(file)).digest('hex');
const read=file=>JSON.parse(readFileSync(file,'utf8'));
for (const [file,expected] of Object.entries(read('input-hashes.json'))) {
  if (digest(file)!==expected) throw Error('Input changed: '+file);
}
const run=(tool,...args)=>execFileSync(process.execPath,['extension/tools/build-'+tool+'.mjs',...args],{stdio:'inherit'});
run('clock','inputs/time-travel','--verified-snapshot');
run('domains','inputs/ads/away.txt');
run('privacy','inputs/package/dist/index.cjs.min.js','inputs/cname.txt','inputs/rules.js');
if (process.argv.includes('--integrated')) {
  const license='extension/src/LICENSE-Time-Travel.txt';
  writeFileSync(license,readFileSync(license,'utf8').replace(/\r?\n/g,'\r\n'));
  process.exit(0);
}
run('ads','inputs/ads');
const files=read('firefox-file-hashes.json');
mkdirSync('dist',{recursive:true});
for (const [name,expected] of Object.entries(files)) {
  const src=name==='manifest.json'?'extension/firefox/manifest.json':'extension/src/'+name;
  if (name==='LICENSE-Time-Travel.txt' && digest(src)!==expected)
    writeFileSync(src,readFileSync(src,'utf8').replace(/\r?\n/g,'\r\n'));
  if (digest(src)!==expected) throw Error('Unexpected result: '+name);
  copyFileSync(src,'dist/'+name);
}
console.log('Verified all '+Object.keys(files).length+' Firefox files in dist/.');
