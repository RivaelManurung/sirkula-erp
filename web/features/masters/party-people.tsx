"use client";

import { useState } from "react";
import { Select } from "@/components/select";

type Contact = { name: string; roleTitle: string; phone: string; email: string; isPrimary: boolean };
type Address = { label: string; addressType: string; address: string; city: string; postalCode: string; isDefault: boolean };
const newAddress = (): Address => ({ label: "", addressType: "billing", address: "", city: "", postalCode: "", isDefault: false });
const newContact = (): Contact => ({ name: "", roleTitle: "", phone: "", email: "", isPrimary: false });

export function PartyPeople({ quick = false }: { quick?: boolean }) {
  const [addresses, setAddresses] = useState<Address[]>([]);
  const [contacts, setContacts] = useState<Contact[]>([]);
  const changeAddress = (index: number, patch: Partial<Address>) =>
    setAddresses((current) => current.map((entry, at) => at === index ? { ...entry, ...patch } : entry));
  const changeContact = (index: number, patch: Partial<Contact>) =>
    setContacts((current) => current.map((entry, at) => at === index ? { ...entry, ...patch } : entry));
  if (quick) {
    const contact = contacts[0] ?? { ...newContact(), isPrimary: true };
    const address = addresses[0] ?? { ...newAddress(), label: "Utama", isDefault: true };
    return <div className="form-fields">
      <input type="hidden" name="contacts" value={JSON.stringify(contact.name.trim() ? [contact] : [])} />
      <input type="hidden" name="addresses" value={JSON.stringify(address.address.trim() ? [address] : [])} />
      <label className="form-field"><span>Narahubung utama</span><input value={contact.name} required={!!(contact.phone.trim() || contact.email.trim())} onChange={(event) => setContacts([{ ...contact, name: event.target.value }])} /></label>
      <label className="form-field"><span>Telepon</span><input type="tel" value={contact.phone}
        onChange={(event) => setContacts([{ ...contact, phone: event.target.value }])} /></label>
      <label className="form-field"><span>Email</span><input type="email" value={contact.email}
        onChange={(event) => setContacts([{ ...contact, email: event.target.value }])} /></label>
      <label className="form-field"><span>Kota</span><input value={address.city} onChange={(event) => setAddresses([{ ...address, city: event.target.value }])} /></label>
      <label className="form-field wide"><span>Alamat utama</span><textarea value={address.address} required={!!address.city.trim()}
        onChange={(event) => setAddresses([{ ...address, address: event.target.value }])} /></label>
    </div>;
  }
  return <>
    <input type="hidden" name="addresses" value={JSON.stringify(addresses)} />
    <input type="hidden" name="contacts" value={JSON.stringify(contacts)} />
    {addresses.map((entry, index) => <fieldset key={index} className="form-fields row-card">
      <legend>Alamat {index + 1}</legend>
      <label className="form-field"><span>Nama alamat *</span><input required value={entry.label} onChange={(event) => changeAddress(index, { label: event.target.value })} /></label>
      <label className="form-field"><span>Jenis alamat</span><Select value={entry.addressType} onChange={(event) => changeAddress(index, { addressType: event.target.value })}>
        <option value="billing">Penagihan</option><option value="shipping">Pengiriman</option>
      </Select></label>
      <label className="form-field wide"><span>Alamat *</span><textarea required value={entry.address} onChange={(event) => changeAddress(index, { address: event.target.value })} /></label>
      <label className="form-field"><span>Kota</span><input value={entry.city} onChange={(event) => changeAddress(index, { city: event.target.value })} /></label>
      <label className="form-field"><span>Kode pos</span><input value={entry.postalCode} onChange={(event) => changeAddress(index, { postalCode: event.target.value })} /></label>
      <label className="form-field form-check"><input type="checkbox" checked={entry.isDefault} onChange={(event) => changeAddress(index, { isDefault: event.target.checked })} /><span>Alamat bawaan</span></label>
      <button type="button" className="button" onClick={() => setAddresses((current) => current.filter((_, at) => at !== index))}>Hapus alamat</button>
    </fieldset>)}
    {contacts.map((entry, index) => <fieldset key={index} className="form-fields row-card">
      <legend>Narahubung {index + 1}</legend>
      <label className="form-field"><span>Nama *</span><input required value={entry.name} onChange={(event) => changeContact(index, { name: event.target.value })} /></label>
      <label className="form-field"><span>Jabatan</span><input value={entry.roleTitle} onChange={(event) => changeContact(index, { roleTitle: event.target.value })} /></label>
      <label className="form-field"><span>Telepon</span><input type="tel" value={entry.phone} onChange={(event) => changeContact(index, { phone: event.target.value })} /></label>
      <label className="form-field"><span>Email</span><input type="email" value={entry.email} onChange={(event) => changeContact(index, { email: event.target.value })} /></label>
      <label className="form-field form-check"><input type="checkbox" checked={entry.isPrimary} onChange={(event) => changeContact(index, { isPrimary: event.target.checked })} /><span>Narahubung utama</span></label>
      <button type="button" className="button" onClick={() => setContacts((current) => current.filter((_, at) => at !== index))}>Hapus narahubung</button>
    </fieldset>)}
    <div className="inline-actions">
      <button type="button" className="button" onClick={() => setAddresses((current) => [...current, newAddress()])}>Tambah alamat</button>
      <button type="button" className="button" onClick={() => setContacts((current) => [...current, newContact()])}>Tambah narahubung</button>
    </div>
  </>;
}
