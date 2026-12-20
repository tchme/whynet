const paths={
 reports:'M7 3h9l5 5v10H7zM16 3v5h5M3 7v15h13M10 11h7M10 14h5',
 tools:'M4 5h4m4 0h8M4 12h10m4 0h2M4 19h2m4 0h10M8 3h4v4H8zM14 10h4v4h-4zM6 17h4v4H6z',
 pulse:'M2 12h5l3-8 4 16 3-8h5',
 journal:'M3 11a9 9 0 1 1 2 7M3 5v6h6M12 7v5l4 2',
 server:'M3 4h18v6H3zM3 14h18v6H3zM7 7h.1M7 17h.1M12 10v4',
 globe:'M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0M2 12h20M12 2c-6 5-6 15 0 20 6-5 6-15 0-20',
 game:'M8 6h8c4 0 5 5 6 11 0 4-4 3-7-1H9c-3 4-7 5-7 1C3 11 4 6 8 6ZM6 11h4m-2-2v4m7-1h.1m2-2h.1',
 app:'M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z',
 pc:'M2 4h20v13H2zM12 17v4M8 21h8',
 help:'M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0M9 9a3 3 0 1 1 4 3q-1 .5-1 2m0 3h.1',
 wifi:'M2 8q10-9 20 0M5 12q7-6 14 0M8 16q4-3 8 0M12 20h.1',
 shield:'M12 2l9 4v6q-1 6-9 10-8-4-9-10V6zM8 12l3 3 5-6',
 page:'M2 4h20v16H2zM2 9h20M6 6.5h.2M6 13h7M6 16h4',
};
export const icon=k=>'<svg aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="'+paths[k]+'"/></svg>'
paths.moon='M21 13A9 9 0 0 1 11 3a9 9 0 1 0 10 10Z'
paths.sun='M17 12a5 5 0 1 1-10 0 5 5 0 1 1 10 0M12 2v2m0 16v2M2 12h2m16 0h2M5 5l1.5 1.5m11 11L19 19M5 19l1.5-1.5m11-11L19 5'
export const logo='<svg viewBox="0 0 40 40" aria-hidden="true"><rect width="40" height="40" rx="13" fill="#2859df"/><path d="M7 16l6 12 7-14 7 14 6-12" fill="none" stroke="white" stroke-width="3.6" stroke-linecap="round" stroke-linejoin="round"/><circle cx="20" cy="8" r="2" fill="#96eaff"/></svg>'
export function landscape(){
let seed=17, random=()=> (seed=seed*16807%2147483647)/2147483647
let trees=''
for(let i=0;i<130;i++){
 let x=380+random()*490,y=211-(x-380)*.18+13*Math.sin(x/47),s=(.12+random()**3*.7)*(x-300)/540
 trees+='<path transform="translate('+x+' '+y+') scale('+s+')" d="M0 -80L-8 -52 -4 -54 -14 -32 -8 -35 -19 -9 -3 -12 -3 5 3 5 3 -12 19 -9 8 -35 14 -32 4 -54 8 -52Z"/>'
}
return `<svg class="scene" viewBox="0 0 860 222" preserveAspectRatio="none" aria-hidden="true">
<defs><linearGradient id="sky" x2="1" y2=".2"><stop stop-color="#f0f6ff"/><stop offset="1" stop-color="#a1d1ff"/></linearGradient><linearGradient id="haze"><stop stop-color="#eaf3ff"/><stop offset="1" stop-color="#eaf3ff" stop-opacity="0"/></linearGradient></defs>
<path fill="url(#sky)" d="M0 0H860V222H0z"/>
<g class="stars">${Array.from({length:72},()=>'<circle cx="'+(340+random()*520)+'" cy="'+(random()*119)+'" r="'+(.4+random()*1.1)+'" fill="white"/>').join('')}</g>
<g class="skyObject"><circle cx="587" cy="86" r="52" fill="#fff" opacity=".22"/><circle cx="587" cy="86" r="41" fill="#ffb368"/></g>
<path class="cloud" fill="#fff" opacity=".8" d="M360 80q5-10 30-9 15-24 34-10 23-45 54 1 20-6 25 7 37 0 42 11ZM735 56q8-11 38-10 14-29 34-18 17-28 53-19v47ZM510 99q8-14 28-10 16-21 34 1 31 1 36 9Z"/>
<path fill="#9abff4" d="M0 184L317 142 395 153 494 109 531 122 571 111 614 117 699 79 735 99 795 74 860 103V222H0"/>
<path fill="#729fea" d="M0 185L296 143 390 163 474 141 526 147 612 115 640 122 707 101 762 122 860 81V222H0"/>
<path fill="#4a80d7" d="M0 189Q249 131 440 171T696 144L860 93V222H0"/>
<path fill="#295bb3" d="M330 222Q540 150 630 129T749 136L860 117V222Z"/>
<g stroke="#173f88" stroke-linecap="round" fill="none"><path stroke-width="3.5" d="M657 134L676 55 696 134M664 107h24m-20-20h16m-8-23V42"/><path stroke-width="2" d="M658 131l30-24-20-20 12-14m14 58-30-24 20-20-12-14"/>
<g class="waves" stroke="#2859df" stroke-width="3"><path d="M664 34q-13 13 0 26m24-26q13 13 0 26M656 26q-20 21 0 42m40-42q20 21 0 42"/></g>
<circle class="beacon" fill="#ff8546" stroke="white" stroke-width="3" cx="676" cy="47" r="7"/>
<path stroke-width="2" d="M506 37q6-1 9 5 2-6 9-7m-46 9q5-1 7 4 2-5 7-5m34 14q4-1 7 3 3-5 7-5"/></g>
<g fill="#183f85"><path d="M360 222Q494 166 601 173T860 104V222Z"/>${trees}</g>
<path fill="url(#haze)" d="M0 0H560V222H0Z"/></svg>`
}
