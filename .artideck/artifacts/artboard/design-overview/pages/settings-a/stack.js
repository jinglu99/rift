// Copies the first window's nav into every later window and marks that window's category.
(function () {
  var wins = document.querySelectorAll('.win');
  var nav = wins[0].querySelector('.nav');
  for (var i = 0; i < wins.length; i++) {
    var w = wins[i];
    var slot = w.querySelector('.nav');
    if (i > 0) slot.innerHTML = nav.innerHTML;
    var on = w.getAttribute('data-on');
    slot.querySelectorAll('[data-k]').forEach(function (it) {
      it.classList.toggle('on', it.getAttribute('data-k') === on);
    });
  }
})();
