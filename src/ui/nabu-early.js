(function(){try{var d=document.documentElement,q=/[?&]lang=(fa|en)(&|$)/.exec(location.search),l=q&&q[1],s=null;
try{s=localStorage}catch(e){}
if(!l&&s)l=s.getItem('nabu.lang');
if(l!=='fa'&&l!=='en')l=/^fa/i.test([].concat(navigator.languages||navigator.language||[]).find(function(x){return/^(fa|en)/i.test(x)})||'')?'fa':'en';
d.lang=l;d.dir=l==='fa'?'rtl':'ltr';if(s&&s.getItem('nabu.theme')==='light')d.dataset.theme='light'}catch(e){}})();
