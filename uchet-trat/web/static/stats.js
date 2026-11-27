const currency = new Intl.NumberFormat("ru-RU", { style: "currency", currency: "RUB" });
const palette = ["#7951d1", "#489b78", "#6285d8", "#e7a24d", "#c46c97", "#52aab0", "#e47d59", "#8a79a6"];
const styles = () => getComputedStyle(document.documentElement);
const charts = [];
const chartLibrary = window.Chart ? Promise.resolve() : new Promise((resolve) => {
  const script = document.createElement("script");
  script.src = "/static/chart.umd.min.js";
  script.onload = resolve;
  script.onerror = resolve;
  document.head.append(script);
});

function formatMoney(cents) {
  return currency.format(cents / 100);
}

function renderList(list, data) {
  list.replaceChildren(...data.map(({ label, amount_cents, category_id }) => {
    const item = document.createElement("li");
    const name = document.createElement("span");
    const total = document.createElement("strong");
    name.textContent = label;
    if (category_id) {
      const marker = document.createElement("span");
      marker.classList.add("chart-marker", "marker-" + category_id);
      marker.setAttribute("aria-hidden", "true");
      name.prepend(marker);
    }
    total.textContent = formatMoney(amount_cents);
    item.append(name, total);
    return item;
  }));
}

function setupChart(name, type) {
  const form = document.getElementById(name + "-form");
  const canvas = document.getElementById(name + "-chart");
  const area = canvas.parentElement;
  const list = document.getElementById(name + "-data");
  const message = document.getElementById(name + "-message");
  let chart;
  let active;

  async function load() {
    active?.abort();
    const request = new AbortController();
    active = request;
    message.textContent = "Загрузка…";
    try {
      const qs = new URLSearchParams(new FormData(form));
      const response = await fetch("/api/stats/by-" + name + "?" + qs, { signal: request.signal });
      const data = await response.json();
      if (!response.ok) throw new Error(data.error || "Не удалось загрузить статистику.");
      await chartLibrary;
      if (request.signal.aborted) return;
      renderList(list, data);
      chart?.destroy();
      area.hidden = !data.some((item) => item.amount_cents > 0) || !window.Chart;
      if (area.hidden) {
        message.textContent = window.Chart ? "За этот период трат нет." : "График недоступен. Суммы приведены в списке.";
        return;
      }

      const color = styles();
      const pie = type === "doughnut";
      chart = new Chart(canvas, {
        type,
        data: {
          labels: data.map(({ label }) => pie ? label : label.slice(0, 3)),
          datasets: [{
            label: "Расходы",
            data: data.map(({ amount_cents }) => amount_cents / 100),
            backgroundColor: pie ? data.map(({ category_id }) => palette[(category_id - 1) % palette.length]) : "#8758de",
            borderColor: color.getPropertyValue("--panel").trim(),
            borderWidth: pie ? 2 : 0,
            borderRadius: pie ? 0 : 5,
          }],
        },
        options: {
          responsive: true,
          maintainAspectRatio: false,
          animation: false,
          color: color.getPropertyValue("--muted").trim(),
          plugins: {
            legend: { display: false },
            tooltip: { callbacks: { label: ({ raw }) => currency.format(raw) } },
          },
          ...(pie ? { cutout: "64%" } : {
            scales: {
              x: { grid: { display: false } },
              y: { beginAtZero: true, ticks: { callback: (value) => value.toLocaleString("ru-RU") + " ₽" },
                grid: { color: color.getPropertyValue("--border").trim() } },
            },
          }),
        },
      });
      message.textContent = "";
    } catch (error) {
      if (request.signal.aborted) return;
      chart?.destroy();
      area.hidden = true;
      list.replaceChildren();
      message.textContent = error instanceof TypeError || error instanceof SyntaxError ? "Не удалось загрузить статистику." : error.message;
    }
  }

  area.hidden = true;
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    load();
  });
  charts.push(load);
  load();
}

setupChart("category", "doughnut");
setupChart("month", "bar");
document.addEventListener("budget-theme", () => charts.forEach((load) => load()));
