db = db.getSiblingDB('catalog_service_db');

db.createCollection('products');
db.createCollection('categories');
db.createCollection('brands');

db.brands.insertMany([
    { _id: "b1", brand_name: "Indofood Agro", website_url: "https://indofood.com" },
    { _id: "b2", brand_name: "Kintamani Coffee Roastery", website_url: "https://kintamanicoffee.id" }
]);

db.products.insertMany([
    {
        sku: "SEM-BMS-005",
        title: "Beras Merah Organik Tabanan 5 Kg",
        base_price: 95000.00,
        brand_id: "b1",
        weight_gram: 5000,
        is_published: true
    }
]);