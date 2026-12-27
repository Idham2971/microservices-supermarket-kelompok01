'use strict';

const amqp = require('amqplib');

const RABBITMQ_URL =
  process.env.RABBITMQ_URI ||
  process.env.RABBITMQ_URL ||
  'amqp://guest:guest@rabbitmq-svc.supermart-k8s.svc.cluster.local:5672/';

const QUEUE_NAME = process.env.NOTIFICATION_QUEUE || 'notifications.q';
const DLX_EXCHANGE = process.env.NOTIFICATION_DLX || 'notifications.dlx';
const DLQ_NAME = process.env.NOTIFICATION_DLQ || `${QUEUE_NAME}.dlq`;
const DLQ_ROUTING_KEY = process.env.NOTIFICATION_DLQ_KEY || `${QUEUE_NAME}.dlq`;
const PREFETCH = Number(process.env.PREFETCH || 10);
const RETRY_DELAY_MS = Number(process.env.RETRY_DELAY_MS || 5000);

let isShuttingDown = false;
let connection = null;
let channel = null;

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

async function handleNotification(payload, routingKey) {
  // Ganti atau perluas bagian ini dengan logika kirim email / webhook / push
  console.log('[Notification Worker] Memproses notifikasi:', {
    timestamp: new Date().toISOString(),
    routingKey,
    payload,
  });
}

async function startWorker() {
  while (!isShuttingDown) {
    try {
      console.log('[Notification Worker] Menghubungkan ke RabbitMQ...');
      connection = await amqp.connect(RABBITMQ_URL);

      connection.on('error', (err) => {
        console.error('[RabbitMQ Connection Error]:', err.message);
      });

      connection.on('close', () => {
        if (!isShuttingDown) {
          console.warn('[RabbitMQ] Koneksi terputus, akan reconnect...');
        }
      });

      channel = await connection.createChannel();

      // Setup Dead-Letter Exchange & Queue
      await channel.assertExchange(DLX_EXCHANGE, 'direct', { durable: true });
      await channel.assertQueue(DLQ_NAME, { durable: true });
      await channel.bindQueue(DLQ_NAME, DLX_EXCHANGE, DLQ_ROUTING_KEY);

      // Setup Main Queue dengan DLX
      await channel.assertQueue(QUEUE_NAME, {
        durable: true,
        arguments: {
          'x-dead-letter-exchange': DLX_EXCHANGE,
          'x-dead-letter-routing-key': DLQ_ROUTING_KEY,
        },
      });

      await channel.prefetch(PREFETCH);
      console.log(`[Notification Worker] Aktif mendengar antrean: ${QUEUE_NAME}`);

      await channel.consume(
        QUEUE_NAME,
        async (msg) => {
          if (!msg) return;

          try {
            const raw = msg.content.toString('utf8');
            const payload = JSON.parse(raw);
            await handleNotification(payload, msg.fields.routingKey);
            channel.ack(msg);
          } catch (err) {
            console.error('[Notification Worker] Pesan gagal diproses -> DLQ:', err.message);
            channel.nack(msg, false, false);
          }
        },
        { noAck: false },
      );

      // Tahan worker tetap aktif selama koneksi hidup
      await new Promise((resolve) => {
        connection.once('close', resolve);
      });
    } catch (err) {
      console.error('[Notification Worker] Gagal menjalankan worker:', err.message);
    } finally {
      channel = null;
      connection = null;
    }

    if (!isShuttingDown) {
      await sleep(RETRY_DELAY_MS);
    }
  }
}

async function shutdown(signal) {
  console.log(`[Notification Worker] Menerima ${signal}, menutup koneksi...`);
  isShuttingDown = true;

  try {
    if (channel) await channel.close();
    if (connection) await connection.close();
  } catch (_) {
    // Abaikan error saat proses berhenti
  }

  process.exit(0);
}

process.on('SIGINT', () => shutdown('SIGINT'));
process.on('SIGTERM', () => shutdown('SIGTERM'));

startWorker();
